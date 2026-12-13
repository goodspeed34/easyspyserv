package server

import "math"

// The audio resampler and rational DDC use the same Blackman-windowed
// fractional-delay FIR. Cutoff is relative to the input Nyquist frequency.
const sincTaps = 257

func firDot(x *[sincTaps]complex128, h *[sincTaps]float64) complex128 {
	var y complex128
	for i, a := range h {
		z := x[i]
		y += complex(real(z)*a, imag(z)*a)
	}
	return y
}

func sincKernel(h *[sincTaps]float64, cutoff, fraction float64) {
	var sum float64
	for i := range h {
		x := float64(i-sincTaps/2) - fraction
		v := cutoff
		if x != 0 {
			v = math.Sin(math.Pi*cutoff*x) / (math.Pi * x)
		}
		theta := math.Pi * x / (sincTaps / 2)
		weight := v * (.42 + .5*math.Cos(theta) + .08*math.Cos(2*theta))
		h[i] = weight
		sum += weight
	}
	for i := range h {
		h[i] /= sum
	}
}
