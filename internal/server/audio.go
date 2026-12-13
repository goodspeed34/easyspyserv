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

// AudioDefaults sets the initial per-listener AF parameters.
func (c *Config) AudioDefaults(side string, width, rate, offset int64) error {
	a := defaultAudio()
	switch side {
	case "usb":
	case "lsb":
		a.sideband = lsb
	default:
		return fmt.Errorf("expected --af-sideband usb or lsb")
	}
	if width < 100 || width > 6000 || rate < 8000 || rate > 48000 || offset < math.MinInt32 || offset > math.MaxInt32 {
		return fmt.Errorf("invalid AF bandwidth, rate or offset")
	}
	a.width = uint32(width)
	a.rate = uint32(rate)
	a.offset = int32(offset)
	if err := a.validate(c.Rate); err != nil {
		return err
	}
	c.audio = a
	return nil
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

// The mixer centers the desired sideband before coarse decimation. A
// fractional-delay lowpass then selects its width and resamples in one pass.
// The output oscillator restores the audio pitch before taking the real part.
const phases = 64
const tapsAF = 257

type audioDSP struct {
	audioConfig
	tuner           channel
	kernel          [phases + 1][tapsAF]float64
	history         [2 * tapsAF]complex128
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
	center := float64(lowEdge) + float64(a.width)/2
	if a.sideband == lsb {
		center = -center
	}
	d.tuner.mix(0, input)
	d.tuner.step = cmplx.Rect(1, -2*math.Pi*(float64(a.offset)+center)/float64(input))
	d.step = cmplx.Rect(1, 2*math.Pi*center/float64(a.rate))
	d.den = uint64(input)
	d.num = uint64(a.rate) << d.tuner.depth
	cutoff := float64(a.width) / fs
	for p := range d.kernel {
		var sum float64
		for i := range d.kernel[p] {
			x := float64(i-tapsAF/2) - float64(p)/phases
			v := cutoff
			if x != 0 {
				v = math.Sin(math.Pi*cutoff*x) / (math.Pi * x)
			}
			theta := math.Pi * x / (tapsAF / 2)
			h := v * (.42 + .5*math.Cos(theta) + .08*math.Cos(2*theta))
			d.kernel[p][i] = h
			sum += h
		}
		for i := range d.kernel[p] {
			d.kernel[p][i] /= sum
		}
	}
	return d
}

func (d *audioDSP) process(b []byte, emit func([]byte) error) error {
	for _, z := range d.tuner.filter(b) {
		if d.pos == 0 {
			d.pos = tapsAF
		}
		d.pos--
		d.history[d.pos], d.history[d.pos+tapsAF] = z, z
		d.phase += d.num
		for d.phase >= d.den {
			d.phase -= d.den
			p := (d.phase*phases + d.num/2) / d.num
			var y complex128
			x := d.history[d.pos : d.pos+tapsAF]
			for i, h := range d.kernel[p] {
				y += x[i] * complex(h, 0)
			}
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
	return nil
}
