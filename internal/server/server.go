package server

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"time"
)

const version = 2<<24 | 1700

var le = binary.LittleEndian

func words(values ...uint32) []byte {
	var b []byte
	for _, v := range values {
		b = le.AppendUint32(b, v)
	}
	return b
}

type command struct {
	id   uint32
	body []byte
}

func read(r io.Reader) (command, error) {
	var h [8]byte
	if _, e := io.ReadFull(r, h[:]); e != nil {
		return command{}, e
	}
	n := le.Uint32(h[4:])
	if n > 256 {
		return command{}, fmt.Errorf("command too large")
	}
	b := make([]byte, n)
	_, e := io.ReadFull(r, b)
	return command{le.Uint32(h[:]), b}, e
}
func encode(b []byte, format uint32) []byte {
	if format == 1 {
		return b
	}
	out := make([]byte, 0, len(b)*int(format))
	for _, v := range b {
		x := int32(v) - 128
		switch format {
		case 2:
			out = le.AppendUint16(out, uint16(x<<8))
		case 3:
			out = append(out, 0, 0, byte(x))
		case 4:
			out = le.AppendUint32(out, math.Float32bits(float32(x)/128))
		}
	}
	return out
}
func (c Config) Serve(conn net.Conn) error {
	defer conn.Close()
	if c.SessionTimeout > 0 {
		expiry := time.AfterFunc(c.SessionTimeout, func() { conn.Close() })
		defer expiry.Stop()
	}
	lo, hi, e := c.Limits()
	if e != nil {
		return e
	}
	if c.Frequency < lo || c.Frequency > hi {
		return fmt.Errorf("invalid frequency")
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	hello, e := read(conn)
	if e != nil {
		return e
	}
	if hello.id != 0 || len(hello.body) < 4 || hello.body[3] != 2 {
		return fmt.Errorf("expected v2 hello")
	}
	refreshIdle := func(streaming bool) {
		deadline := time.Time{}
		if !streaming && c.IdleTimeout > 0 {
			deadline = time.Now().Add(c.IdleTimeout)
		}
		conn.SetReadDeadline(deadline)
	}
	refreshIdle(false)
	var seq [5]uint32
	send := func(kind, stream uint32, b []byte) error {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		h := words(version, kind, stream, seq[stream], uint32(len(b)))
		seq[stream]++
		_, err := conn.Write(append(h, b...))
		return err
	}
	var iq channel
	display := spectrum{width: 1024, span: 100}
	iq.input = c.rec.samples
	display.input = c.rec.samples
	bounds := func(ch *channel) (uint32, uint32) {
		if c.shared == nil {
			return lo, hi
		}
		half := (int64(c.Rate) - (int64(c.Rate) >> ch.depth)) / 2
		return uint32(max(int64(lo), int64(c.Frequency)-half)), uint32(min(int64(hi), int64(c.Frequency)+half))
	}
	syncClient := func() error {
		control := uint32(1)
		if c.shared != nil {
			control = 0
		}
		a, b := bounds(&iq)
		d, g := bounds(&display.channel)
		f := int64(c.Frequency)
		return send(1, 0, words(control, 0, c.Frequency, uint32(f+iq.offset), uint32(f+display.channel.offset), a, b, d, g))
	}
	if e = send(0, 0, words(3, 0, c.Rate, c.Rate, maxStages, 0, 0, lo, hi, uint32(8*c.rec.bytes()), 0, 0)); e != nil {
		return e
	}
	if e = syncClient(); e != nil {
		return e
	}
	commands := make(chan command)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(commands)
		for {
			cmd, err := read(conn)
			if err != nil {
				return
			}
			select {
			case commands <- cmd:
			case <-done:
				return
			}
		}
	}()
	var data chan []byte
	var cancel context.CancelFunc
	var result chan error
	stop := func() {
		if data != nil {
			cancel()
			<-result
			data = nil
			result = nil
		}
	}
	defer stop()
	mode := uint32(1)

	start := func() {
		iq.tune(iq.offset, c.Rate)
		display.tune(display.channel.offset, c.Rate)
		display.pending = nil
		display.next = time.Time{}
		data, result, cancel = c.startCapture(context.Background(), 32)
	}
	var restarts restartBudget
	format := uint32(1)
	for {
		select {
		case err := <-result:
			data = nil
			cancel()
			return err
		case b := <-data:
			if b == nil {
				return nil
			}
			if mode&4 != 0 {
				if pixels := display.frame(b, time.Now()); pixels != nil {
					if e = send(301, 4, pixels); e != nil {
						return e
					}
				}
			}
			if mode&1 != 0 {
				payload := iq.iq(b, format)
				if len(payload) > 0 {
					e = send(99+format, 1, payload)
				}
				if e != nil {
					return e
				}
			}
		case cmd, ok := <-commands:
			if !ok {
				return nil
			}
			if data == nil {
				refreshIdle(false)
			}
			if cmd.id == 3 {
				if e = send(2, 0, cmd.body); e != nil {
					return e
				}
				continue
			}
			if cmd.id != 2 || len(cmd.body) != 8 {
				return fmt.Errorf("invalid setting")
			}
			key, v := le.Uint32(cmd.body), le.Uint32(cmd.body[4:])
			switch key {
			case 0:
				if v != 1 && v != 4 && v != 5 {
					return fmt.Errorf("unsupported stream mask")
				}
				if mode != v {
					iq.tune(iq.offset, c.Rate)
					display.tune(display.channel.offset, c.Rate)
					display.pending = nil
				}
				mode = v
			case 1:
				if v > 1 {
					return fmt.Errorf("invalid stream switch")
				}
				if v == 0 {
					stop()
					refreshIdle(false)
				} else if data == nil {
					if !restarts.allow(time.Now()) {
						return fmt.Errorf("capture restart limit exceeded")
					}
					refreshIdle(true)
					start()
				}
			case 100:
				if v < 1 || v > 4 {
					return fmt.Errorf("unsupported IQ format")
				}
				format = v
			case 101, 201:
				if v < lo || v > hi {
					return fmt.Errorf("frequency outside range")
				}
				if c.shared != nil {
					target := &iq
					if key == 201 {
						target = &display.channel
						display.pending = nil
					}
					target.tune(int64(v)-int64(c.Frequency), c.Rate)
				} else if v != c.Frequency {
					active := data != nil
					if active && !restarts.allow(time.Now()) {
						return fmt.Errorf("capture restart limit exceeded")
					}
					stop()
					c.Frequency = v
					if active {
						start()
					}
				}
				if e = syncClient(); e != nil {
					return e
				}
			case 102, 202:
				if v > maxStages {
					return fmt.Errorf("unsupported decimation")
				}
				if key == 102 {
					iq.depth = v
					iq.tune(iq.offset, c.Rate)
				} else {
					display.depth = v
					display.tune(display.channel.offset, c.Rate)
					display.pending = nil
				}
				if c.shared != nil {
					if e = syncClient(); e != nil {
						return e
					}
				}
			case 200:
				if v != 1 {
					return fmt.Errorf("only U8 spectrum supported")
				}
			case 203:
				if int32(v) < -100 || int32(v) > 100 {
					return fmt.Errorf("invalid FFT offset")
				}
				display.offset = float64(int32(v))
			case 204:
				if v < 10 || v > 150 {
					return fmt.Errorf("invalid FFT span")
				}
				display.span = float64(v)
			case 205:
				if v < 100 || v > 32768 {
					return fmt.Errorf("invalid FFT width")
				}
				display.width = int(v)
				display.pending = nil
			}
		}
	}
}

// Per-session token bucket limits process churn from rapid start/stop and tuning.
type restartBudget struct {
	last   time.Time
	tokens float64
}

func (r *restartBudget) allow(now time.Time) bool {
	if r.last.IsZero() {
		r.tokens = 10
	} else {
		r.tokens = min(10, r.tokens+now.Sub(r.last).Seconds()*5)
	}
	r.last = now
	if r.tokens < 1 {
		return false
	}
	r.tokens--
	return true
}
