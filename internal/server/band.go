package server

import (
	"math"
	"math/cmplx"
	"slices"
)

type captureBlock struct {
	raw  []byte
	band []complex128
}

// Only the hub mutates this filter. Once enabled it needs one complete
// block to replace any history left from a previous capture.
type centralChannel struct {
	channel
	warm bool
}

func (c *centralChannel) next(raw []byte, rate uint32) []complex128 {
	c.depth = centralDepth(rate)
	x := c.filter(raw)
	if !c.warm {
		c.warm = true
		return nil
	}
	return slices.Clone(x)
}

// The common rate depends only on the capture rate, never on a subscriber.
// Reserve at least 120 kS/s and bound the filter history to one input block.
func centralDepth(rate uint32) uint32 {
	var depth uint32
	for depth < 5 && rate>>(depth+1) >= 120000 {
		depth++
	}
	return depth
}

func (d *audioDSP) useBand(rate uint32) {
	depth := centralDepth(rate)
	group := 1 << depth
	freq := float64(d.offset) + d.center()
	// Only use the flat inner half of the common Nyquist interval.
	if depth == 0 || depth > d.tuner.depth || (math.Abs(freq)+float64(d.width)/2)*4*float64(group) > float64(rate) {
		return
	}
	d.bandDepth = depth
	d.tuner.depth -= depth
	// The cascade selects input index group-1 with 31*(group-1) delay.
	// Move the mixer past it while retaining the original phase reference.
	angle := -2 * math.Pi * freq / float64(rate)
	d.tuner.step = cmplx.Rect(1, angle*float64(group))
	d.tuner.osc = cmplx.Rect(1, -angle*30*float64(group-1))
}

// Supply the same filter locally during startup or while draining queued
// blocks from before the hub saw the request. At depth <=5 the cascade
// needs at most 64*(2^5-1) prior samples, less than a 4096-pair block.
func centralBand(previous, raw []byte, depth uint32) []complex128 {
	c := channel{depth: depth}
	if len(previous) > 0 {
		tail := 2 * 64 * ((1 << depth) - 1)
		c.filter(previous[max(0, len(previous)-tail):])
	}
	return c.filter(raw)
}

func (d *audioDSP) processBlock(b captureBlock, emit func([]byte) error) error {
	if d.bandDepth == 0 {
		return d.process(b.raw, emit)
	}
	band := b.band
	if d.previous == nil || band == nil {
		band = centralBand(d.previous, b.raw, d.bandDepth)
	}
	d.previous = b.raw
	d.tuner.scratch = append(d.tuner.scratch[:0], band...)
	return d.resample(d.tuner.filterComplex(d.tuner.scratch), emit)
}
