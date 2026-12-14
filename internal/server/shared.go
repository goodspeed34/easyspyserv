package server

import (
	"context"
	"fmt"
	"sync/atomic"
)

type listener struct {
	blocks chan<- captureBlock
	ended  chan error
}
type hub struct {
	join, leave chan *listener
	done        chan struct{}
	blocks      atomic.Uint64
	bandUsers   atomic.Int32
}

// Shared returns a fixed-center configuration. One actor owns the source and
// subscriber set. Blocks are immutable and may be read by many sessions.
func (c Config) Shared(ctx context.Context) Config {
	h := &hub{join: make(chan *listener), leave: make(chan *listener), done: make(chan struct{})}
	go h.run(ctx, c)
	c.shared = h
	return c
}
func (h *hub) subscribe(ctx context.Context, out chan<- captureBlock) error {
	l := &listener{out, make(chan error, 1)}
	select {
	case h.join <- l:
	case <-ctx.Done():
		return nil
	case <-h.done:
		return context.Canceled
	}
	select {
	case e := <-l.ended:
		return e
	case <-ctx.Done():
	}
	select {
	case h.leave <- l:
	case <-h.done:
	}
	return nil
}
func (h *hub) run(ctx context.Context, c Config) {
	defer close(h.done)
	clients := make(map[*listener]bool)
	var central centralChannel
	var data chan captureBlock
	var result chan error
	var cancel context.CancelFunc
	stop := func() {
		if result != nil {
			cancel()
			<-result
			result = nil
			data = nil
		}
	}
	defer stop()
	finish := func(e error) {
		for l := range clients {
			l.ended <- e
			delete(clients, l)
		}
	}
	for {
		select {
		case <-ctx.Done():
			finish(ctx.Err())
			return
		case l := <-h.join:
			clients[l] = true
			if result == nil {
				data, result, cancel = c.startCapture(ctx, 4)
			}
		case l := <-h.leave:
			delete(clients, l)
		case b := <-data:
			if b.raw != nil {
				h.blocks.Add(1)
			}
			if h.bandUsers.Load() > 0 && b.raw != nil {
				b.band = central.next(b.raw, c.Rate)
			} else {
				central.warm = false
			}
			for l := range clients {
				select {
				case l.blocks <- b:
					if b.raw == nil {
						delete(clients, l)
					}
				default:
					l.ended <- fmt.Errorf("slow subscriber")
					delete(clients, l)
				}
			}
		case e := <-result:
			cancel()
			result = nil
			data = nil
			finish(e)
		}
		if len(clients) == 0 {
			central.warm = false
			stop()
		}
	}
}

// Wait joins the capture worker after cancellation of a shared configuration.
func (c Config) Wait() {
	if c.shared != nil {
		<-c.shared.done
	}
}
func (c Config) Blocks() uint64 { return c.shared.blocks.Load() }

// Prime retains a subscription until the caller cancels it.
func (c Config) Prime(ctx context.Context) error {
	ch := make(chan captureBlock, 4)
	done := make(chan error, 1)
	go func() { done <- c.shared.subscribe(ctx, ch) }()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return fmt.Errorf("source stopped")
	case b := <-ch:
		if b.raw == nil {
			return fmt.Errorf("no input")
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ch:
			}
		}
	}()
	return nil
}
