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
	conn.SetReadDeadline(time.Time{})
	var seq [2]uint32
	send := func(kind, stream uint32, b []byte) error {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		h := words(version, kind, stream, seq[stream], uint32(len(b)))
		seq[stream]++
		_, err := conn.Write(append(h, b...))
		return err
	}
	syncClient := func() error { f := c.Frequency; return send(1, 0, words(1, 0, f, f, f, lo, hi, lo, hi)) }
	if e = send(0, 0, words(3, 0, c.Rate, c.Rate, 0, 0, 0, lo, hi, 8, 0, 0)); e != nil {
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
	start := func() {
		ctx, cf := context.WithCancel(context.Background())
		cancel = cf
		data = make(chan []byte, 4)
		result = make(chan error, 1)
		go func(cfg Config, q chan []byte, end chan error) { end <- cfg.capture(ctx, q) }(c, data, result)
	}
	format := uint32(1)
	for {
		select {
		case err := <-result:
			data = nil
			cancel()
			return err
		case b := <-data:
			if e = send(99+format, 1, encode(b, format)); e != nil {
				return e
			}
		case cmd, ok := <-commands:
			if !ok {
				return nil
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
				if v != 1 {
					return fmt.Errorf("only IQ mode supported")
				}
			case 1:
				if v == 0 {
					stop()
				} else if v == 1 && data == nil {
					start()
				}
			case 100:
				if v < 1 || v > 4 {
					return fmt.Errorf("unsupported IQ format")
				}
				format = v
			case 101:
				if v < lo || v > hi {
					return fmt.Errorf("frequency outside range")
				}
				if v != c.Frequency {
					active := data != nil
					stop()
					c.Frequency = v
					if active {
						start()
					}
				}
				if e = syncClient(); e != nil {
					return e
				}
			case 102:
				if v != 0 {
					return fmt.Errorf("decimation unavailable")
				}
			}
		}
	}
}
