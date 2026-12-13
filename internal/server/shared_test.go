package server

import (
	"context"
	"testing"
	"time"
)

func TestShared(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := (Config{Device: "tone", Rate: 320000, Frequency: 100000000}).Shared(ctx)
	q := make(chan []byte, 32)
	slow := &listener{make(chan []byte), make(chan error, 1)}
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
