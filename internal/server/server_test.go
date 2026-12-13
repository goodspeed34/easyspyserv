package server

import (
	"bytes"
	"context"
	"io"
	"net"
	"os/exec"
	"testing"
	"time"
)

func TestSession(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	b.SetDeadline(time.Now().Add(3 * time.Second))
	end := make(chan error, 1)
	go func() { end <- (Config{Device: "tone", Rate: 2400000, Frequency: 100000000}).Serve(a) }()
	write := func(v ...uint32) {
		t.Helper()
		if _, err := b.Write(words(v...)); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(kind, stream, size uint32) []byte {
		t.Helper()
		h := make([]byte, 20)
		if _, e := io.ReadFull(b, h); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(h[:12], words(0x020006a4, kind, stream)) || le.Uint32(h[16:]) != size {
			t.Fatalf("unexpected header %x", h)
		}
		body := make([]byte, size)
		if _, e := io.ReadFull(b, body); e != nil {
			t.Fatal(e)
		}
		return body
	}
	write(0, 4, version)
	receive(0, 0, 48)
	receive(1, 0, 36)
	write(3, 0)
	receive(2, 0, 0)
	write(2, 8, 101, 99000000)
	if le.Uint32(receive(1, 0, 36)[12:]) != 99000000 {
		t.Fatal("retune")
	}
	write(2, 8, 100, 2)
	write(2, 8, 1, 1)
	if !bytes.Equal(receive(101, 1, 16384)[:4], []byte{0, 90, 0, 0}) {
		t.Fatal("tone")
	}
	b.Close()
	select {
	case <-end:
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled")
	}
}
func TestBadFrames(t *testing.T) {
	for _, b := range [][]byte{nil, words(1), words(2, 8, 1), words(3, 257)} {
		if _, e := read(bytes.NewReader(b)); e == nil {
			t.Fatal(b)
		}
	}
}
func TestEncoding(t *testing.T) {
	for i, want := range [][]byte{{0}, {0, 128}, {0, 0, 128}, {0, 0, 128, 191}} {
		if got := encode(nil, []byte{0}, uint32(i+1)); !bytes.Equal(got, want) {
			t.Fatal(got)
		}
	}
}
func TestLimits(t *testing.T) {
	for _, d := range []string{"tone", "rtl", "hackrf"} {
		if _, _, e := (Config{Device: d, Rate: 2400000}).Limits(); e != nil {
			t.Fatal(e)
		}
		if _, _, e := (Config{Device: d}).Limits(); e == nil {
			t.Fatal("accepted zero rate")
		}
	}
}

func TestRTL(t *testing.T) {
	b := bytes.NewBufferString("RTL0abcdefgh")
	if err := setupRTL(b, Config{Rate: 0x123456, Frequency: 0x789abcde}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), []byte{2, 0, 18, 52, 86, 1, 120, 154, 188, 222}) {
		t.Fatalf("%x", b.Bytes())
	}
	if setupRTL(bytes.NewBufferString("bad greeting"), Config{}) == nil {
		t.Fatal("bad magic accepted")
	}
}

func TestExternalDriver(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := Config{Device: "exec", Args: []string{python, "../../examples/driver.py"}, Frequency: 100000000, Rate: 2400000}
	q := make(chan captureBlock)
	end := make(chan error, 1)
	go func() { end <- c.capture(ctx, q) }()
	select {
	case block := <-q:
		b := block.raw
		if !bytes.Equal(b[:4], []byte{208, 128, 128, 208}) {
			t.Fatal("invalid external samples")
		}
	case e := <-end:
		t.Fatalf("early exit %v", e)
	case <-ctx.Done():
		t.Fatal("timeout")
	}
	cancel()
	select {
	case <-end:
	case <-time.After(3 * time.Second):
		t.Fatal("driver did not exit")
	}
}

func TestRestartBudget(t *testing.T) {
	var r restartBudget
	now := time.Now()
	for i := 0; i < 10; i++ {
		if !r.allow(now) {
			t.Fatal("burst blocked")
		}
	}
	if r.allow(now) || r.allow(now.Add(199*time.Millisecond)) {
		t.Fatal("excess start")
	}
	if !r.allow(now.Add(201 * time.Millisecond)) {
		t.Fatal("did not refill")
	}
}
