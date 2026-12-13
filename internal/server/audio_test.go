package server

import (
	"math"
	"math/cmplx"
	"testing"
)

func TestSSB(t *testing.T) {
	for _, side := range []uint32{usb, lsb} {
		sign := 1.
		if side == lsb {
			sign = -1
		}
		for _, width := range []uint32{100, 1800, 2700, 6000} {
			const input = 96000
			a := defaultAudio()
			a.format = 4
			a.sideband = side
			a.width = width
			a.offset = 9500
			d := newAudio(a, input, samples{4, true})
			var output []float64
			wanted := 350.
			if width > 100 {
				wanted = 1300
			}
			stop := float64(width) + 800
			for j := 0; j < 12; j++ {
				var b []byte
				for i := 0; i < 4096; i++ {
					phase := 2 * math.Pi * float64(j*4096+i) / input
					z := cmplx.Rect(.25, phase*(9500+sign*wanted)) + cmplx.Rect(.25, phase*(9500-sign*1000)) + cmplx.Rect(.25, phase*(9500+sign*stop))
					b = appendPCM(b, real(z), 4)
					b = appendPCM(b, imag(z), 4)
				}
				if err := d.process(b, func(payload []byte) error {
					for len(payload) > 0 {
						output = append(output, float64(math.Float32frombits(le.Uint32(payload))))
						payload = payload[4:]
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if len(output)+len(d.pending)/4 != 24576 {
				t.Fatal("sample clock drift")
			}
			amplitude := func(hz float64) float64 {
				var sum complex128
				for i, v := range output[4800:24000] {
					sum += cmplx.Rect(v, 2*math.Pi*hz*float64(i)/48000)
				}
				return 2 * cmplx.Abs(sum) / 19200
			}
			pass, opposite, blocked := amplitude(wanted), amplitude(1000), amplitude(stop)
			t.Logf("side %d width %d: pass %.4f opposite %.1f dBc stop %.1f dBc", side, width, pass, 20*math.Log10(opposite/pass), 20*math.Log10(blocked/pass))
			if pass < .23 || pass > .27 || opposite > .00025 || blocked > .00025 {
				t.Fatal("poor sideband separation")
			}
		}
	}
}
func TestAudioLimits(t *testing.T) {
	for _, a := range []audioConfig{
		{2, 48000, 0, 2700, 0}, {2, 48000, 3, 2700, 0}, {2, 8000, usb, 3800, 0},
		{2, 48000, usb, 99, 0}, {2, 48000, lsb, 6001, 0}, {2, 48000, lsb, 2700, -23000},
		{2, 48000, usb, 2700, 23000}, {5, 48000, lsb, 2700, 0},
	} {
		if a.validate(48000) == nil {
			t.Fatal(a)
		}
	}
}

func TestAudioKernelCoverage(t *testing.T) {
	for _, input := range []uint32{8000, 44100, 48000, 96000, 192000, 1234567, 2400000, 20000000} {
		for _, rate := range []uint32{8000, 11025, 44100, 48000} {
			a := defaultAudio()
			a.rate = rate
			d := newAudio(a, input, samples{})
			var phase uint64
			for i := 0; i < 4096; i++ {
				phase += d.num
				for phase >= d.den {
					phase -= d.den
					p := (phase*phases + d.num/2) / d.num
					if d.kernel[p] == nil {
						t.Fatalf("input %d rate %d phase %d", input, rate, p)
					}
				}
				if phase == 0 {
					break
				}
			}
		}
	}
}

func TestAudioVector(t *testing.T) {
	if !vectorFIR {
		t.Skip("AVX unavailable")
	}
	var x [sincTaps]complex128
	var h [6]*[sincTaps]float64
	for i := range x {
		x[i] = complex(math.Sin(float64(i)), math.Cos(float64(i)))
	}
	for k := range h {
		h[k] = new([sincTaps]float64)
		for i := range h[k] {
			h[k][i] = math.Sin(float64(k+1) * float64(i+1))
		}
	}
	for n := 3; n <= 6; n++ {
		var y [6]complex128
		audioVector(&x, &h, &y, n)
		for i := 0; i < n; i++ {
			if y[i] != firDot(&x, h[i]) {
				t.Fatalf("phase %d of %d", i, n)
			}
		}
	}
}
