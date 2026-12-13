package server

import (
	"math"
	"math/cmplx"
	"time"
)

const maxStages = 6

// A 63-tap Blackman half-band filter. Odd taps except the center are zero.
// Each pair of inputs yields one output. Keep state across capture blocks.
var taps = func() [16]float64 {
	var h [16]float64
	var sum float64
	for i := range h {
		x := float64(2*i - 31)
		a := math.Pi * x / 31
		h[i] = math.Sin(math.Pi*x/2) / (math.Pi * x) * (.42 + .5*math.Cos(a) + .08*math.Cos(2*a))
		sum += h[i]
	}
	for i := range h {
		h[i] *= .25 / sum
	}
	return h
}()

type halfBand struct {
	history [64]complex128
	pos     int
}

func (f *halfBand) down(x []complex128) []complex128 {
	for j := 0; j < len(x); j += 2 {
		f.pos = (f.pos + 2) & 63
		p := f.pos
		f.history[(p-1)&63], f.history[p] = x[j], x[j+1]
		y := f.history[(p-31)&63] * .5
		for k, a := range taps {
			y += complex(a, 0) * (f.history[(p-2*k)&63] + f.history[(p-62+2*k)&63])
		}
		x[j/2] = y
	}
	return x[:len(x)/2]
}

type channel struct {
	input     samples
	offset    int64
	step, osc complex128
	depth     uint32
	filters   [12]halfBand
	scratch   []complex128
}

func (c *channel) filter(b []byte) []complex128 {
	stride := 2 * c.input.bytes()
	if cap(c.scratch) < len(b)/stride {
		c.scratch = make([]complex128, len(b)/stride)
	}
	x := c.scratch[:len(b)/stride]
	for i := range x {
		x[i] = complex(c.input.value(b[stride*i:]), c.input.value(b[stride*i+stride/2:]))
	}
	if c.step != 0 && c.step != 1 {
		for i := range x {
			x[i] *= c.osc
			c.osc *= c.step
		}
		c.osc /= complex(cmplx.Abs(c.osc), 0)
	}
	for i := uint32(0); i < c.depth; i++ {
		x = c.filters[i].down(x[:len(x)&^1])
	}
	return x
}
func (c *channel) iq(b []byte, format uint32) []byte {
	if c.depth == 0 && c.input.bytes() == 1 {
		return encode(b, format)
	}
	x := c.filter(b)
	out := make([]byte, 0, len(x)*2*int(format))
	for _, z := range x {
		out = appendPCM(out, real(z), format)
		out = appendPCM(out, imag(z), format)
	}
	return out
}

func appendPCM(out []byte, v float64, format uint32) []byte {
	if format == 4 {
		return le.AppendUint32(out, math.Float32bits(float32(v)))
	}
	scale := float64(uint64(1) << (8*format - 1))
	n := int32(max(-scale, min(scale-1, math.Round(v*scale))))
	switch format {
	case 1:
		return append(out, byte(n+128))
	case 2:
		return le.AppendUint16(out, uint16(n))
	default:
		return append(out, byte(n), byte(n>>8), byte(n>>16))
	}
}

// In-place radix-2 transform in natural frequency order.
func fft(x []complex128) {
	for i, j := 1, 0; i < len(x); i++ {
		bit := len(x) / 2
		for j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for n := 2; n <= len(x); n *= 2 {
		step := cmplx.Rect(1, -2*math.Pi/float64(n))
		for start := 0; start < len(x); start += n {
			w := complex(1, 0)
			for k := start; k < start+n/2; k++ {
				a, b := x[k], w*x[k+n/2]
				x[k], x[k+n/2] = a+b, a-b
				w *= step
			}
		}
	}
}

type spectrum struct {
	channel
	width        int
	offset, span float64
	pending      []complex128
	next         time.Time
}

func (s *spectrum) frame(b []byte, now time.Time) []byte {
	x := s.filter(b)
	if now.Before(s.next) {
		return nil
	}
	n := 1024
	for n < s.width {
		n *= 2
	}
	s.pending = append(s.pending, x...)
	if len(s.pending) < n {
		return nil
	}
	buf := s.pending[:n]
	s.pending = s.pending[:0]
	s.next = now.Add(time.Second / 20)
	for i := range buf {
		win := (1 - math.Cos(2*math.Pi*float64(i)/float64(n))) / float64(n)
		buf[i] *= complex(win, 0)
	}
	fft(buf)
	pixels := make([]byte, s.width)
	for i, z := range buf {
		col := (i + n/2) % n * s.width / n
		db := 10 * math.Log10(real(z)*real(z)+imag(z)*imag(z))
		level := byte(max(0, min(255, math.Round(255*(1+(db+s.offset)/s.span)))))
		pixels[col] = max(pixels[col], level)
	}
	return pixels
}

// tune keeps the entire requested output band inside the capture.
func (c *channel) tune(offset int64, rate uint32) {
	limit := (int64(rate) - (int64(rate) >> c.depth)) / 2
	offset = max(-limit, min(limit, offset))
	c.mix(offset, rate)
}
func (c *channel) mix(offset int64, rate uint32) {
	*c = channel{input: c.input, depth: c.depth, offset: offset, osc: 1, step: cmplx.Rect(1, -2*math.Pi*float64(offset)/float64(rate))}
}
