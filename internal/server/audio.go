package server

import (
	"fmt"
	"math"
	"math/cmplx"
)

// Private EasySpyServ settings. The public header defines audio message IDs
// but does not define how to configure a demodulator.
const (
	afFormat uint32 = 0x45530001 + iota
	afRate
	afSideband
	afOffset
	afBandwidth
)
const (
	usb     uint32 = 1
	lsb     uint32 = 2
	lowEdge        = 300
)

type audioConfig struct {
	format, rate, sideband, width uint32
	offset                        int32
}

func defaultAudio() audioConfig {
	return audioConfig{format: 2, rate: 48000, sideband: usb, width: 2700}
}

func (a audioConfig) validate(input uint32) error {
	if input < 8000 || a.rate < 8000 || a.rate > 48000 || a.format < 1 || a.format > 4 || a.sideband != usb && a.sideband != lsb {
		return fmt.Errorf("invalid SSB configuration")
	}
	if a.width < 100 || a.width > 6000 || 2*(lowEdge+a.width) >= a.rate {
		return fmt.Errorf("invalid SSB bandwidth")
	}
	lo, hi := int64(lowEdge), int64(lowEdge+a.width)
	if a.sideband == lsb {
		lo, hi = -hi, -lo
	}
	if 2*(int64(a.offset)+lo) < -int64(input) || 2*(int64(a.offset)+hi) > int64(input) {
		return fmt.Errorf("SSB passband outside capture")
	}
	return nil
}

func (a audioConfig) center() float64 {
	center := float64(lowEdge) + float64(a.width)/2
	if a.sideband == lsb {
		return -center
	}
	return center
}

// The mixer centers the desired sideband before coarse decimation. A
// fractional-delay lowpass then selects its width and resamples in one pass.
// The output oscillator restores the audio pitch before taking the real part.
const phases = 64

type audioDSP struct {
	audioConfig
	tuner           channel
	bandDepth       uint32
	previous        []byte
	kernel          [phases + 1]*[sincTaps]float64
	history         [2 * sincTaps]complex128
	pos             int
	osc, step       complex128
	phase, den, num uint64
	pending         []byte
}

func newAudio(a audioConfig, input uint32, src samples) *audioDSP {
	d := &audioDSP{audioConfig: a, osc: 1}
	fs := float64(input)
	d.tuner.input = src
	for fs >= 2*max(4000, 2.6*float64(a.width)) && d.tuner.depth < 12 {
		fs /= 2
		d.tuner.depth++
	}
	center := a.center()
	d.tuner.mix(0, input)
	d.tuner.step = cmplx.Rect(1, -2*math.Pi*(float64(a.offset)+center)/float64(input))
	d.step = cmplx.Rect(1, 2*math.Pi*center/float64(a.rate))
	d.den = uint64(input)
	d.num = uint64(a.rate) << d.tuner.depth
	cutoff := float64(a.width) / fs
	// Residual phase is always a multiple of gcd(num, den) below num.
	// Simple rate ratios need only a few of the 65 possible kernels.
	g, r := d.num, d.den
	for r != 0 {
		g, r = r, g%r
	}
	count := d.num / g
	kernels := make([][sincTaps]float64, min(count, phases+1))
	for index := range kernels {
		p := uint64(index)
		if count <= phases {
			p = (p*phases + count/2) / count
		}
		d.kernel[p] = &kernels[index]
		sincKernel(d.kernel[p], cutoff, float64(p)/phases)
	}
	return d
}

func (d *audioDSP) process(b []byte, emit func([]byte) error) error {
	return d.resample(d.tuner.filter(b), emit)
}

func (d *audioDSP) resample(input []complex128, emit func([]byte) error) error {
	for _, z := range input {
		if d.pos == 0 {
			d.pos = sincTaps
		}
		d.pos--
		d.history[d.pos], d.history[d.pos+sincTaps] = z, z
		d.phase += d.num
		if d.phase < d.den {
			continue
		}
		x := (*[sincTaps]complex128)(d.history[d.pos:])
		// Consecutive output phases for this input share the entire history.
		// Collect up to six at a time, keeping the sample clock integer-exact.
		for d.phase >= d.den {
			var kernels [6]*[sincTaps]float64
			var values [6]complex128
			n := 0
			for n < len(kernels) && d.phase >= d.den {
				d.phase -= d.den
				p := (d.phase*phases + d.num/2) / d.num
				kernels[n] = d.kernel[p]
				n++
			}
			if vectorFIR && n >= 3 {
				audioVector(x, &kernels, &values, n)
			} else {
				for k, h := range kernels[:n] {
					values[k] = firDot(x, h)
				}
			}
			for _, y := range values[:n] {
				v := real(y * d.osc)
				d.osc *= d.step
				d.pending = appendPCM(d.pending, max(-1, min(1, v)), d.format)
				if len(d.pending) >= int(d.rate/100*d.format) {
					if err := emit(d.pending); err != nil {
						return err
					}
					d.pending = d.pending[:0]
					d.osc /= complex(cmplx.Abs(d.osc), 0)
				}
			}
		}
	}
	return nil
}
