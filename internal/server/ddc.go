package server

import (
	"fmt"
	"math/bits"
	"slices"
)

// Private EasySpyServ extensions. The public stage settings remain exponents.
const (
	iqRate uint32 = 0x45530101 + iota
	iqDivisor
	fftRate
	fftDivisor
	maxDivisor = 4096
)

type ddcConfig struct {
	rate, divisor uint32
}

func (c *channel) setDDC(key, value, input uint32) error {
	var cfg ddcConfig
	if value != 0 {
		switch key {
		case iqRate, fftRate:
			if value > input || uint64(value)*maxDivisor < uint64(input) {
				return fmt.Errorf("unsupported DDC rate")
			}
			cfg.rate = value
		case iqDivisor, fftDivisor:
			if value > maxDivisor {
				return fmt.Errorf("unsupported DDC divisor")
			}
			cfg.divisor = value
		default:
			return fmt.Errorf("unknown DDC setting")
		}
	}
	c.ddc = cfg
	c.depth = 0
	c.tune(c.offset, input)
	return nil
}

// Round fractional output widths up so that tuning never crosses a band edge.
func (c *channel) halfRange(input uint32) int64 {
	width := int64(input) >> c.depth
	if c.ddc.rate != 0 {
		width = int64(c.ddc.rate)
	}
	if v := int64(c.ddc.divisor); v != 0 {
		width = (int64(input) + v - 1) / v
	}
	return (int64(input) - width) / 2
}

func (cfg ddcConfig) plan(input uint32) (uint32, *rateConverter) {
	num, den := uint64(cfg.rate), uint64(input)
	if cfg.divisor != 0 {
		num, den = 1, uint64(cfg.divisor)
	}
	if den%num == 0 && bits.OnesCount64(den/num) == 1 {
		return uint32(bits.TrailingZeros64(den / num)), nil
	}
	// Keep the final output inside the flat part of the preceding half-band
	// filter. The remaining conversion ratio is between 1 and 2.5.
	var depth uint32
	for den*2 >= (num<<depth)*5 {
		depth++
	}
	return depth, &rateConverter{num: num, den: den}
}

// The clock counts original input samples, even for a short final WAV block.
// At a coarse sample time the preceding window ends with that sample. Between
// samples the FIR shifts forward by the fractional part of the timestamp.
type rateConverter struct {
	num, den, clock uint64
	kernel          [][sincTaps]float64
	history         []complex128
	tail            []complex128
	output          []complex128
	discard         bool
	interpolate     bool
}

func (d *rateConverter) prepare(step uint64) {
	g, r := step, d.den
	for r != 0 {
		g, r = r, g%r
	}
	// Small ratios visit a finite set of exact phases. For larger ratios
	// interpolate adjacent phases to keep memory bounded per listener.
	d.interpolate = step/g > 128
	phases := min(step/g, 128)
	d.kernel = make([][sincTaps]float64, phases+1)
	for i := range d.kernel {
		sincKernel(&d.kernel[i], .94*float64(step)/float64(d.den), float64(i)/float64(phases))
	}
}

// process runs after mixing and owns the partial coarse group between calls.
func (d *rateConverter) process(c *channel, x []complex128) []complex128 {
	group := 1 << c.depth
	step := uint64(group) * d.num
	before := len(d.tail)
	elapsed := d.clock + uint64(len(x))*d.num
	first := d.den - d.clock + uint64(before)*d.num
	count := int(elapsed / d.den)
	d.clock = elapsed % d.den
	if before != 0 {
		x = append(d.tail, x...)
	}
	end := len(x) &^ (group - 1)
	coarse := c.decimate(x[:end])
	if d.history == nil {
		d.history = make([]complex128, sincTaps, sincTaps+4096/group)
	}
	buf := append(d.history, coarse...)
	if before != 0 {
		d.tail = x[:0]
	}
	d.tail = append(d.tail[:0], x[end:]...)
	d.output = d.output[:0]
	if !d.discard && count != 0 {
		if d.kernel == nil {
			d.prepare(step)
		}
		d.output = slices.Grow(d.output, count)
		if vectorFIR {
			d.batch(buf, first, step, count)
		}
		for i := len(d.output); i < count; i++ {
			t := first + uint64(i)*d.den
			h, p, residual := d.window(buf, t, step)
			y := firDot(h, &d.kernel[p])
			if residual != 0 {
				next := firDot(h, &d.kernel[p+1])
				y += complex(float64(residual)/float64(step), 0) * (next - y)
			}
			d.output = append(d.output, y)
		}
	}
	copy(buf, buf[len(coarse):])
	d.history = buf[:sincTaps]
	return d.output
}

func (c *channel) stage() uint32 {
	if c.ddc != (ddcConfig{}) {
		return 0
	}
	return c.depth
}

func (d *rateConverter) window(buf []complex128, t, step uint64) (*[sincTaps]complex128, uint64, uint64) {
	index := int(t / step)
	phase := (t % step) * uint64(len(d.kernel)-1)
	return (*[sincTaps]complex128)(buf[index:]), phase / step, phase % step
}

func (d *rateConverter) batch(buf []complex128, first, step uint64, count int) {

	// Exact phase tables produce four outputs per batch. Interpolation
	// uses two neighboring kernels for each of two output samples.
	batch := 4
	if d.interpolate {
		batch = 2
	}
	for count-len(d.output) >= batch {
		var x [4]*[sincTaps]complex128
		var h [4]*[sincTaps]float64
		var y [4]complex128
		var weights [2]float64
		for k := 0; k < batch; k++ {
			t := first + uint64(len(d.output)+k)*d.den
			window, p, r := d.window(buf, t, step)
			if d.interpolate {
				x[k*2], x[k*2+1] = window, window
				h[k*2], h[k*2+1] = &d.kernel[p], &d.kernel[p+1]
				weights[k] = float64(r) / float64(step)
			} else {
				x[k], h[k] = window, &d.kernel[p]
			}
		}
		rateVector(&x, &h, &y)
		if d.interpolate {
			for k, w := range weights {
				d.output = append(d.output, y[2*k]+complex(w, 0)*(y[2*k+1]-y[2*k]))
			}
		} else {
			d.output = append(d.output, y[:]...)
		}
	}

}
