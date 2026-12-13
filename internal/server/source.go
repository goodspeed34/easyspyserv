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
	"path/filepath"
	"strconv"
	"time"
)

type Config struct {
	rec                         recording
	path                        string
	loop                        bool
	host                        string
	IdleTimeout, SessionTimeout time.Duration
	shared                      *hub
	Device                      string
	Address                     string
	Args                        []string
	Signed                      bool
	Rate, Frequency             uint32
}

// ExtIO configures a trusted, architecture-matched Windows helper and DLL.
func (c *Config) ExtIO(dll, host string) error {
	if dll == "" || host == "" {
		return fmt.Errorf("extio requires --dll and --extio-host")
	}
	path, e := filepath.Abs(dll)
	if e != nil {
		return e
	}
	info, e := os.Stat(path)
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a DLL file: %s", path)
	}
	binary, e := exec.LookPath(host)
	if e != nil {
		return e
	}
	c.Device = "extio"
	c.host = binary
	c.path = path
	c.rec.samples = samples{4, true}
	return nil
}

func (c Config) Limits() (uint32, uint32, error) {
	switch c.Device {
	case "wav":
		if c.rec.rate != 0 {
			return 0, ^uint32(0), nil
		}
	case "extio":
		if c.path != "" && c.Rate > 0 && c.Rate <= 100000000 {
			return 0, 2147483647, nil
		}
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
func (c Config) capture(ctx context.Context, out chan<- captureBlock) error {
	if c.shared != nil {
		return c.shared.subscribe(ctx, out)
	}
	if c.Device == "wav" {
		return c.play(ctx, out)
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
		if c.Device == "extio" {
			cmd = exec.CommandContext(ctx, c.host, c.path, f, r)
			input, e := cmd.StdinPipe()
			if e != nil {
				return e
			}
			defer input.Close()
			cmd.Cancel = input.Close
			cmd.WaitDelay = 2 * time.Second
		}
		cmd.Stderr = os.Stderr
		pipe, e := cmd.StdoutPipe()
		if e != nil {
			return e
		}
		if e = cmd.Start(); e != nil {
			return e
		}
		defer func() {
			pipe.Close()
			if c.Device == "extio" {
				cmd.Cancel()
				timer := time.AfterFunc(2*time.Second, func() { cmd.Process.Kill() })
				defer timer.Stop()
			} else {
				cmd.Process.Kill()
			}
			cmd.Wait()
		}()
		src = pipe
	}
	const samples = 4096
	if src == nil {
		return tone(ctx, out, c.Rate)
	}
	for {
		b := make([]byte, 2*samples*c.rec.bytes())
		if _, e := io.ReadFull(src, b); e != nil {
			return e
		}
		if c.Device == "hackrf" || (c.Device == "exec" && c.Signed) {
			for i := range b {
				b[i] ^= 128
			}
		}
		select {
		case out <- captureBlock{raw: b}:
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

func (c Config) startCapture(parent context.Context, capacity int) (chan captureBlock, chan error, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	q := make(chan captureBlock, capacity)
	result := make(chan error, 1)
	go func() { result <- c.capture(ctx, q) }()
	return q, result, cancel
}

// tone schedules absolute block deadlines. A late wakeup can deliver multiple
// blocks without losing samples. Rebase after a long downstream stall.
func tone(ctx context.Context, out chan<- captureBlock, rate uint32) error {
	const size = 4096
	a, b := rate, uint32(10000)
	for b != 0 {
		a, b = b, a%b
	}
	period := int(rate / a)
	var table []byte
	var phase uint32
	fill := func(buf []byte) {
		for i := 0; i < len(buf); i += 2 {
			sn, cs := math.Sincos(2 * math.Pi * float64(phase) / float64(rate))
			buf[i], buf[i+1] = byte(128+90*cs), byte(128+90*sn)
			phase = (phase + 10000) % rate
		}
	}
	// Reuse immutable, overlapping blocks for short, repeating waveforms.
	if period <= 65536 {
		table = make([]byte, 2*(period+size))
		fill(table)
	}
	pos := 0
	next := time.Now()
	step := time.Second * size / time.Duration(rate)
	remainder := time.Second * size % time.Duration(rate)
	var fraction time.Duration
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		next = next.Add(step)
		fraction += remainder
		if fraction >= time.Duration(rate) {
			next = next.Add(1)
			fraction -= time.Duration(rate)
		}
		if delay := time.Until(next); delay > 0 {
			timer.Reset(delay)
			select {
			case <-ctx.Done():
				return nil
			case <-timer.C:
			}
		} else if delay < -100*time.Millisecond {
			next = time.Now()
		}
		var buf []byte
		if table != nil {
			buf = table[2*pos : 2*(pos+size)]
			pos = (pos + size) % period
		} else {
			buf = make([]byte, 2*size)
			fill(buf)
		}
		select {
		case out <- captureBlock{raw: buf}:
		case <-ctx.Done():
			return nil
		}
	}
}
