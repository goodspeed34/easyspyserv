package server

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"slices"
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
func encode(dst, b []byte, format uint32) []byte {
	if format == 1 {
		return b
	}
	out := slices.Grow(dst[:0], len(b)*int(format))
	switch format {
	case 2:
		// Spread four bytes into the high bytes of signed little-endian words.
		for len(b) >= 4 {
			v := uint64(le.Uint32(b) ^ 0x80808080)
			v = (v | v<<16) & 0x0000ffff0000ffff
			v = (v | v<<8) & 0x00ff00ff00ff00ff
			out = le.AppendUint64(out, v<<8)
			b = b[4:]
		}
		for _, v := range b {
			out = append(out, 0, v^128)
		}
	case 3:
		for _, v := range b {
			out = append(out, 0, 0, v^128)
		}
	case 4:
		for _, v := range b {
			out = le.AppendUint32(out, math.Float32bits((float32(v)-128)/128))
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
	var header [20]byte
	var parts [2][]byte
	var packet net.Buffers
	send := func(kind, stream uint32, b []byte) error {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		le.PutUint32(header[:], version)
		le.PutUint32(header[4:], kind)
		le.PutUint32(header[8:], stream)
		le.PutUint32(header[12:], seq[stream])
		le.PutUint32(header[16:], uint32(len(b)))
		seq[stream]++
		// WriteTo uses scatter/gather on TCP and consumes the slice headers.
		parts[0], parts[1] = header[:], b
		packet = parts[:]
		_, err := packet.WriteTo(conn)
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
		half := ch.halfRange(c.Rate)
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
	var data chan captureBlock
	var cancel context.CancelFunc
	var result chan error
	var audio *audioDSP
	resetAudio := func() {
		if audio != nil && audio.bandDepth != 0 {
			c.shared.bandUsers.Add(-1)
		}
		audio = nil
	}

	stop := func() {
		resetAudio()
		if data != nil {
			cancel()
			<-result
			data = nil
			result = nil
		}
	}
	defer stop()
	mode := uint32(1)
	enabled := false
	af := defaultAudio()
	emitAudio := func(b []byte) error { return send(199+af.format, 2, b) }

	start := func() {
		resetAudio()
		iq.tune(iq.offset, c.Rate)
		display.tune(display.channel.offset, c.Rate)
		display.pending = nil
		display.next = time.Time{}
		data, result, cancel = c.startCapture(context.Background(), 32)
	}
	var restarts restartBudget
	format := uint32(1)
	applyMode := func() error {
		if !enabled || mode == 0 {
			stop()
			refreshIdle(false)
			return nil
		}
		if mode&2 != 0 {
			if err := af.validate(c.Rate); err != nil {
				return err
			}
		}
		if data == nil {
			if !restarts.allow(time.Now()) {
				return fmt.Errorf("capture restart limit exceeded")
			}
			refreshIdle(true)
			start()
		}
		return nil
	}
	settings := func() map[uint32]uint32 {
		active := uint32(0)
		if enabled {
			active = 1
		}
		return map[uint32]uint32{0: mode, 1: active, 2: 0, 100: format, 101: uint32(int64(c.Frequency) + iq.offset), 102: iq.stage(), 103: 0,
			200: 1, 201: uint32(int64(c.Frequency) + display.channel.offset), 202: display.stage(), 203: uint32(int32(display.offset)), 204: uint32(display.span), 205: uint32(display.width),
			iqRate: iq.ddc.rate, iqDivisor: iq.ddc.divisor, fftRate: display.ddc.rate, fftDivisor: display.ddc.divisor,
			afFormat: af.format, afRate: af.rate, afSideband: af.sideband, afOffset: uint32(af.offset), afBandwidth: af.width}
	}
	for {
		select {
		case err := <-result:
			data = nil
			cancel()
			return err
		case block := <-data:
			b := block.raw
			if b == nil {
				if audio != nil && len(audio.pending) > 0 {
					return emitAudio(audio.pending)
				}
				return nil
			}
			if mode&4 != 0 {
				if pixels := display.frame(b, time.Now()); pixels != nil {
					if e = send(301, 4, pixels); e != nil {
						return e
					}
				}
			}
			if mode&2 != 0 {
				if audio == nil {
					audio = newAudio(af, c.Rate, c.rec.samples)
					if c.shared != nil && c.rec.bytes() == 1 && c.Rate >= 480000 {
						audio.useBand(c.Rate)
						if audio.bandDepth != 0 {
							c.shared.bandUsers.Add(1)
						}
					}
				}
				if e = audio.processBlock(block, emitAudio); e != nil {
					return e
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
			if cmd.id == 1 && len(cmd.body) == 4 {
				key := le.Uint32(cmd.body)
				if v, exists := settings()[key]; exists {
					if e = send(3, 0, words(key, v)); e != nil {
						return e
					}
				}
				continue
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
				if v > 7 {
					return fmt.Errorf("unsupported stream mask")
				}
				if mode != v {
					resetAudio()
					iq.tune(iq.offset, c.Rate)
					display.tune(display.channel.offset, c.Rate)
					display.pending = nil
				}
				mode = v
				if e = applyMode(); e != nil {
					return e
				}
			case 1:
				if v > 1 {
					return fmt.Errorf("invalid stream switch")
				}
				enabled = v == 1
				if e = applyMode(); e != nil {
					return e
				}
			case afFormat, afRate, afSideband, afOffset, afBandwidth:
				switch key {
				case afFormat:
					af.format = v
				case afRate:
					af.rate = v
				case afSideband:
					af.sideband = v
				case afOffset:
					af.offset = int32(v)
				case afBandwidth:
					af.width = v
				}
				if enabled && mode&2 != 0 {
					if err := af.validate(c.Rate); err != nil {
						return err
					}
				}
				resetAudio()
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
			case iqRate, iqDivisor, fftRate, fftDivisor:
				target := &iq
				if key == fftRate || key == fftDivisor {
					target = &display.channel
					display.pending = nil
					display.next = time.Time{}
				}
				if err := target.setDDC(key, v, c.Rate); err != nil {
					return err
				}
				if e = syncClient(); e != nil {
					return e
				}
			case 102, 202:
				if v > maxStages {
					return fmt.Errorf("unsupported decimation")
				}
				if key == 102 {
					iq.ddc = ddcConfig{}
					iq.depth = v
					iq.tune(iq.offset, c.Rate)
				} else {
					display.ddc = ddcConfig{}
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
