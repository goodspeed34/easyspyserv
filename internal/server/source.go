package server

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"
)

type Config struct {
	shared          *hub
	Device          string
	Address         string
	Args            []string
	Signed          bool
	Rate, Frequency uint32
}

func (c Config) Limits() (uint32, uint32, error) {
	switch c.Device {
	case "exec":
		if len(c.Args) > 0 && c.Rate > 0 && c.Rate <= 100000000 {
			return 0, ^uint32(0), nil
		}
	case "tone":
		if c.Rate >= 48000 && c.Rate <= 20000000 {
			return 0, 4000000000, nil
		}
	case "rtl", "rtl_tcp":
		if c.Rate >= 900001 && c.Rate <= 3200000 {
			return 24000000, 1766000000, nil
		}
	case "hackrf":
		if c.Rate >= 2000000 && c.Rate <= 20000000 {
			return 1000000, 4000000000, nil
		}
	}
	return 0, 0, fmt.Errorf("unsupported device or rate: %v", c)
}
func (c Config) capture(ctx context.Context, out chan<- []byte) error {
	if c.shared != nil {
		return c.shared.subscribe(ctx, out)
	}
	var src io.Reader
	if c.Device == "rtl_tcp" {
		d := net.Dialer{Timeout: 5 * time.Second}
		conn, e := d.DialContext(ctx, "tcp", c.Address)
		if e != nil {
			return e
		}
		defer conn.Close()
		unregister := context.AfterFunc(ctx, func() { conn.Close() })
		defer unregister()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		if e = setupRTL(conn, c); e != nil {
			return e
		}
		conn.SetDeadline(time.Time{})
		src = conn
	} else if c.Device != "tone" {
		f, r := strconv.FormatUint(uint64(c.Frequency), 10), strconv.Itoa(int(c.Rate))
		cmd := exec.CommandContext(ctx, "rtl_sdr", "-f", f, "-s", r, "-")
		if c.Device == "hackrf" {
			cmd = exec.CommandContext(ctx, "hackrf_transfer", "-r", "-", "-f", f, "-s", r)
		}
		if c.Device == "exec" {
			args := append([]string{}, c.Args[1:]...)
			cmd = exec.CommandContext(ctx, c.Args[0], append(args, f, r)...)
		}
		cmd.Stderr = os.Stderr
		pipe, e := cmd.StdoutPipe()
		if e != nil {
			return e
		}
		if e = cmd.Start(); e != nil {
			return e
		}
		defer func() { pipe.Close(); cmd.Process.Kill(); cmd.Wait() }()
		src = pipe
	}
	const samples = 4096
	var phase float64
	if src == nil {
		ticker := time.NewTicker(time.Second * samples / time.Duration(c.Rate))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
			b := make([]byte, 2*samples)
			for i := 0; i < len(b); i += 2 {
				s, co := math.Sincos(phase)
				phase = math.Mod(phase+2*math.Pi*10000/float64(c.Rate), 2*math.Pi)
				b[i] = byte(128 + 90*co)
				b[i+1] = byte(128 + 90*s)
			}
			select {
			case out <- b:
			case <-ctx.Done():
				return nil
			}
		}
	}
	for {
		b := make([]byte, 2*samples)
		if _, e := io.ReadFull(src, b); e != nil {
			return e
		}
		if c.Device == "hackrf" || (c.Device == "exec" && c.Signed) {
			for i := range b {
				b[i] ^= 128
			}
		}
		select {
		case out <- b:
		case <-ctx.Done():
			return nil
		}
	}
}

func setupRTL(rw io.ReadWriter, c Config) error {
	var h [12]byte
	if _, e := io.ReadFull(rw, h[:]); e != nil {
		return e
	}
	if string(h[:4]) != "RTL0" {
		return fmt.Errorf("invalid rtl_tcp greeting")
	}
	for _, setting := range []struct {
		id    byte
		value uint32
	}{{2, c.Rate}, {1, c.Frequency}} {
		if _, e := rw.Write(binary.BigEndian.AppendUint32([]byte{setting.id}, setting.value)); e != nil {
			return e
		}
	}
	return nil
}

func (c Config) startCapture(parent context.Context, capacity int) (chan []byte, chan error, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	q := make(chan []byte, capacity)
	result := make(chan error, 1)
	go func() { result <- c.capture(ctx, q) }()
	return q, result, cancel
}
