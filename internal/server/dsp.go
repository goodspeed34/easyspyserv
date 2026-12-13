package server

import (
	"math"
	"math/bits"
	"math/cmplx"
	"slices"
	"sync"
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

// Split the half-band FIR into a delay for the even samples and a
// symmetric convolution for the odd samples. Keep both histories in time
// order so adjacent outputs can be evaluated together.
type halfBand struct {
	odd  [31]complex128
	even [15]complex128
}

func (f *halfBand) down(x []complex128) []complex128 {
	const chunk = 256
	var odd [31 + chunk]complex128
	var even [15 + chunk]complex128
	out := x[:len(x)/2]
	dst := out
	for len(dst) > 0 {
		n := min(len(dst), chunk)
		copy(odd[:], f.odd[:])
		copy(even[:], f.even[:])
		i := 0
		if vectorFIR && n >= 16 {
			i = n &^ 15
			splitVector(&x[0], &even[15], &odd[31], i)
		}
		for k := i; k < n; k++ {
			even[k+15], odd[k+31] = x[2*k], x[2*k+1]
		}
		copy(f.odd[:], odd[n:n+31])
		copy(f.even[:], even[n:n+15])
		if i > 0 {
			downVector(&dst[0], &even[0], &odd[0], i)
		}
		for ; i < n; i++ {
			h := odd[i : i+32]
			y := even[i] * .5
			// Four taps per iteration retain the original summation order.
			for k := 0; k < 16; k += 4 {
				z0 := h[k] + h[31-k]
				y += complex(taps[k]*real(z0), taps[k]*imag(z0))
				z1 := h[k+1] + h[30-k]
				y += complex(taps[k+1]*real(z1), taps[k+1]*imag(z1))
				z2 := h[k+2] + h[29-k]
				y += complex(taps[k+2]*real(z2), taps[k+2]*imag(z2))
				z3 := h[k+3] + h[28-k]
				y += complex(taps[k+3]*real(z3), taps[k+3]*imag(z3))
			}
			dst[i] = y
		}
		dst = dst[n:]
		x = x[2*n:]
	}
	return out
}

type channel struct {
	input     samples
	offset    int64
	step, osc complex128
	depth     uint32
	ddc       ddcConfig
	converter *rateConverter
	filters   [12]halfBand
	scratch   []complex128
	output    []byte
}

func (c *channel) filter(b []byte) []complex128 {
	stride := 2 * c.input.bytes()
	if cap(c.scratch) < len(b)/stride {
		c.scratch = make([]complex128, len(b)/stride)
	}
	x := c.scratch[:len(b)/stride]
	if stride == 2 {
		i := 0
		if vectorFIR && len(x) >= 8 {
			i = len(x) &^ 7
			decodeVector(&b[0], &x[0], i)
		}
		for ; i < len(x); i++ {
			x[i] = complex((float64(b[2*i])-128)/128, (float64(b[2*i+1])-128)/128)
		}
	} else if stride == 4 {
		for i := range x {
			x[i] = complex(float64(int16(le.Uint16(b[4*i:])))/32768, float64(int16(le.Uint16(b[4*i+2:])))/32768)
		}
	} else {
		for i := range x {
			x[i] = complex(c.input.value(b[stride*i:]), c.input.value(b[stride*i+stride/2:]))
		}
	}
	return c.filterComplex(x)
}

func (c *channel) filterComplex(x []complex128) []complex128 {
	if c.step != 0 && c.step != 1 {
		osc, step := c.osc, c.step
		for i := range x {
			x[i] *= osc
			osc *= step
		}
		c.osc = osc / complex(cmplx.Abs(osc), 0)
	}
	if c.converter != nil {
		return c.converter.process(c, x)
	}
	return c.decimate(x)
}

func (c *channel) decimate(x []complex128) []complex128 {
	for i := uint32(0); i < c.depth; i++ {
		x = c.filters[i].down(x[:len(x)&^1])
	}
	return x
}

func (c *channel) passthrough() bool {
	return c.converter == nil && c.depth == 0 && (c.step == 0 || c.step == 1)
}

// The caller must finish sending the returned slice before the next call.
func (c *channel) iq(b []byte, format uint32) []byte {
	if c.passthrough() {
		width := c.input.bytes()
		// Integer PCM and wire IQ share the same little-endian representation.
		// Wire format 4 is float, even for 32-bit integer input.
		if c.input.floating {
			if width == 4 && format == 4 && normalizedFloat32(b) {
				return b
			}
			out := slices.Grow(c.output[:0], len(b)/width*int(format))
			for len(b) >= width {
				out = appendPCM(out, c.input.value(b), format)
				b = b[width:]
			}
			c.output = out
			return out
		}
		if format <= 3 && width == int(format) {
			return b
		}
		if width >= 2 && width <= 4 {
			c.output = convertInteger(c.output, b, width, format)
			return c.output
		}
		if width == 1 {
			c.output = encode(c.output, b, format)
			return c.output
		}
	}
	x := c.filter(b)
	out := slices.Grow(c.output[:0], len(x)*2*int(format))
	for _, z := range x {
		out = appendPCM(out, real(z), format)
		out = appendPCM(out, imag(z), format)
	}
	c.output = out
	return out
}

// IEEE 754 magnitudes sort as unsigned integers. This rejects NaNs and
// infinities as well as samples that must be clipped before transmission.
func normalizedFloat32(b []byte) bool {
	for len(b) >= 4 {
		if le.Uint32(b)&0x7fffffff > 0x3f800000 {
			return false
		}
		b = b[4:]
	}
	return len(b) == 0
}

// Convert left-justified signed PCM directly, without complex scratch space.
// For narrowing, round ties away from zero and saturate the positive endpoint.
func convertInteger(dst, b []byte, width int, format uint32) []byte {
	out := slices.Grow(dst[:0], len(b)/width*int(format))
	if width == 2 && format == 3 {
		for len(b) >= 2 {
			out = append(out, 0, b[0], b[1])
			b = b[2:]
		}
		return out
	}
	if width == 2 && format == 4 {
		for len(b) >= 2 {
			v := int16(le.Uint16(b))
			out = le.AppendUint32(out, math.Float32bits(float32(v)/32768))
			b = b[2:]
		}
		return out
	}
	for len(b) >= width {
		var v int32
		switch width {
		case 2:
			v = int32(le.Uint16(b)) << 16
		case 3:
			v = int32(le.Uint16(b))<<8 | int32(b[2])<<24
		case 4:
			v = int32(le.Uint32(b))
		}
		switch format {
		case 4:
			out = le.AppendUint32(out, math.Float32bits(float32(v)/2147483648))
		case 1:
			out = append(out, byte(min(127, roundShift(v, 24))+128))
		case 2:
			out = le.AppendUint16(out, uint16(min(32767, roundShift(v, 16))))
		case 3:
			n := min(8388607, roundShift(v, 8))
			out = append(out, byte(n), byte(n>>8), byte(n>>16))
		}
		b = b[width:]
	}
	return out
}

func roundShift(v int32, bits uint) int32 {
	return int32((int64(v) + (1 << (bits - 1)) + int64(v>>31)) >> bits)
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

// Each power-of-two stage shares one immutable twiddle table across
// sessions. Build in recurrence order to preserve the original rounding.
var twiddles [16]struct {
	once  sync.Once
	roots []complex128
}

func rootsFor(n int) []complex128 {
	t := &twiddles[bits.TrailingZeros(uint(n))]
	t.once.Do(func() {
		t.roots = make([]complex128, n/2)
		step := cmplx.Rect(1, -2*math.Pi/float64(n))
		w := complex(1, 0)
		for k := range t.roots {
			t.roots[k] = w
			w *= step
		}
	})
	return t.roots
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
		roots := rootsFor(n)
		for start := 0; start < len(x); start += n {
			left, right := x[start:start+n/2], x[start+n/2:start+n]
			for k, w := range roots {
				a, b := left[k], w*right[k]
				left[k], right[k] = a+b, a-b
			}
		}
	}
}

type spectrum struct {
	channel
	width        int
	offset, span float64
	pending      []complex128
	window       []float64
	pixels       []byte
	next         time.Time
}

// Each stage retains at most 64 inputs. A suffix covering all cascaded
// histories replaces everything the skipped prefix could contribute.
// Drop only whole decimation groups and advance the mixer in the same order.
func (s *spectrum) advance(b []byte) {
	if d := s.converter; d != nil {
		d.discard = true
		s.filter(b)
		d.discard = false
		return
	}
	group := 1 << s.depth
	stride := 2 * s.input.bytes()
	skip := (len(b)/stride - 64*(group-1)) &^ (group - 1)
	if skip > 0 {
		if s.step != 0 && s.step != 1 {
			osc := s.osc
			for i := 0; i < skip; i++ {
				osc *= s.step
			}
			s.osc = osc
		}
		b = b[skip*stride:]
	}
	s.filter(b)
}

func (s *spectrum) frame(b []byte, now time.Time) []byte {
	if now.Before(s.next) {
		// Only stateful channels need the intervening samples.
		if !s.passthrough() {
			s.advance(b)
		}
		return nil
	}
	n := 1024
	for n < s.width {
		n *= 2
	}
	if s.passthrough() {
		b = b[:min(len(b), (n-len(s.pending))*2*s.input.bytes())]
	}
	x := s.filter(b)
	if cap(s.pending) < n {
		s.pending = slices.Grow(s.pending, n-len(s.pending))
	}
	s.pending = append(s.pending, x[:min(len(x), n-len(s.pending))]...)
	if len(s.pending) < n {
		return nil
	}
	buf := s.pending[:n]
	s.pending = s.pending[:0]
	s.next = now.Add(time.Second / 20)
	if len(s.window) != n {
		s.window = make([]float64, n)
		for i := range s.window {
			s.window[i] = (1 - math.Cos(2*math.Pi*float64(i)/float64(n))) / float64(n)
		}
	}
	for i, win := range s.window {
		buf[i] *= complex(win, 0)
	}
	fft(buf)
	if len(s.pixels) != s.width {
		s.pixels = make([]byte, s.width)
	} else {
		clear(s.pixels)
	}
	pixels := s.pixels
	shift := bits.TrailingZeros(uint(n))
	for i, z := range buf {
		col := (i ^ (n / 2)) * s.width >> shift
		db := 10 * math.Log10(real(z)*real(z)+imag(z)*imag(z))
		level := byte(max(0, min(255, math.Round(255*(1+(db+s.offset)/s.span)))))
		pixels[col] = max(pixels[col], level)
	}
	return pixels
}

// tune keeps the entire requested output band inside the capture.
func (c *channel) tune(offset int64, rate uint32) {
	limit := c.halfRange(rate)
	offset = max(-limit, min(limit, offset))
	cfg := c.ddc
	c.mix(offset, rate)
	if cfg != (ddcConfig{}) {
		c.ddc = cfg
		c.depth, c.converter = cfg.plan(rate)
	}
}
func (c *channel) mix(offset int64, rate uint32) {
	*c = channel{input: c.input, depth: c.depth, offset: offset, osc: 1, step: cmplx.Rect(1, -2*math.Pi*float64(offset)/float64(rate))}
}
