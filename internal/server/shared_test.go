package server

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestShared(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := (Config{Device: "tone", Rate: 320000, Frequency: 100000000}).Shared(ctx)
	q := make(chan captureBlock, 32)
	slow := &listener{make(chan captureBlock), make(chan error, 1)}
	fast := &listener{q, make(chan error, 1)}
	for _, l := range []*listener{fast, slow} {
		select {
		case c.shared.join <- l:
		case <-ctx.Done():
			t.Fatal("join stalled")
		}
	}
	select {
	case e := <-slow.ended:
		if e == nil {
			t.Fatal("missing slow consumer error")
		}
	case <-ctx.Done():
		t.Fatal("slow consumer retained")
	}
	for i := 0; i < 3; i++ {
		select {
		case <-q:
		case <-ctx.Done():
			t.Fatal("stream stalled")
		}
	}
	cancel()
	select {
	case <-c.shared.done:
	case <-time.After(time.Second):
		t.Fatal("source still active")
	}
}

func TestSharedAudioRetune(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	c := (Config{Device: "tone", Rate: 1000000, Frequency: 14100000}).Shared(ctx)
	defer func() { cancel(); c.Wait() }()
	server, client := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(4 * time.Second))
	done := make(chan error, 1)
	go func() { done <- c.Serve(server) }()
	send := func(v ...uint32) {
		t.Helper()
		if _, err := client.Write(words(v...)); err != nil {
			t.Fatal(err)
		}
	}
	receive := func() uint32 {
		t.Helper()
		var h [20]byte
		if _, err := io.ReadFull(client, h[:]); err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(io.Discard, client, int64(le.Uint32(h[16:]))); err != nil {
			t.Fatal(err)
		}
		return le.Uint32(h[4:])
	}
	send(0, 4, version)
	if receive() != 0 || receive() != 1 {
		t.Fatal("handshake")
	}
	send(2, 8, 0, 2)
	send(2, 8, 1, 1)
	for _, offset := range []uint32{9000, 100000, 9000} {
		send(2, 8, afOffset, offset)
		want := int32(1)
		if offset == 100000 {
			want = 0
		}
		// A frame may already be in flight when the setting is sent.
		for {
			if receive() != 201 {
				t.Fatal("missing audio")
			}
			if c.shared.bandUsers.Load() == want {
				break
			}
		}

	}
	client.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("session shutdown")
	}
	if c.shared.bandUsers.Load() != 0 {
		t.Fatal("filter still requested after disconnect")
	}
}
