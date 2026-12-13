package server

import (
	"math"
	"math/cmplx"
	"math/rand"
	"slices"
	"sync"
	"testing"
)

func TestCentralHistory(t *testing.T) {
	rng := rand.New(rand.NewSource(456))
	for depth := uint32(2); depth <= 5; depth++ {
		ref := channel{depth: depth}
		var prev []byte
		for _, size := range []int{4096, 4096, 4096, 301} {
			raw := make([]byte, 2*size)
			rng.Read(raw)
			if !slices.Equal(ref.filter(raw), centralBand(prev, raw, depth)) {
				t.Fatalf("depth %d size %d", depth, size)
			}
			prev = raw
		}
	}
}

func TestBandSharing(t *testing.T) {
	const rate = 5000000
	rng := rand.New(rand.NewSource(456))
	prev, raw := make([]byte, 8192), make([]byte, 8192)
	rng.Read(prev)
	rng.Read(raw)
	var central centralChannel
	central.next(prev, rate)
	block := captureBlock{raw: raw, band: central.next(raw, rate)}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := defaultAudio()
			a.offset = int32(-5000 * i)
			d := newAudio(a, rate, samples{})
			d.useBand(rate)
			if d.bandDepth != 5 {
				t.Error("not using central band")
				return
			}
			emit := func([]byte) error { return nil }
			if i != 0 {
				d.processBlock(captureBlock{raw: prev}, emit)
			}
			d.processBlock(block, emit)
			if i == 0 {
				fresh := newAudio(a, rate, samples{})
				fresh.useBand(rate)
				fresh.processBlock(captureBlock{raw: raw}, emit)
				if fresh.history != d.history {
					t.Error("new listener inherited history")
				}
			}
		}(i)
	}
	wg.Wait()
	if !slices.Equal(block.band, centralBand(prev, raw, 5)) {
		t.Fatal("mutated shared samples")
	}
	a := defaultAudio()
	a.offset = 100000
	d := newAudio(a, rate, samples{})
	d.useBand(rate)
	if d.bandDepth != 0 {
		t.Fatal("off-center band selected")
	}
}

func TestCentralSignal(t *testing.T) {
	// A strong blocker one common sample rate away aliases onto a second
	// in-band audio tone unless filtered before the shared decimation.
	for _, rate := range []uint32{1000000, 5000000} {
		for _, side := range []uint32{usb, lsb} {
			a := defaultAudio()
			a.width = 3000
			a.format = 4
			a.sideband = side
			sign := 1.
			if side == lsb {
				sign = -1
			}
			fs := float64(rate)
			common := fs / float64(uint64(1)<<centralDepth(rate))
			a.offset = int32(-sign * math.Floor(common/4))
			d := newAudio(a, rate, samples{})
			d.useBand(rate)
			if d.bandDepth == 0 {
				t.Fatal("expected central band")
			}
			var audio []float64
			var prev []byte
			for block := 0; len(audio) < 9600; block++ {
				raw := make([]byte, 8192)
				for i := 0; i < 4096; i++ {
					theta := 2 * math.Pi * float64(block*4096+i) / fs
					z := cmplx.Rect(1, theta*(float64(a.offset)+sign*1200)) + cmplx.Rect(110, theta*(float64(a.offset)+sign*(2100+common)))
					raw[2*i] = byte(math.Round(128 + real(z)))
					raw[2*i+1] = byte(math.Round(128 + imag(z)))
				}
				d.processBlock(captureBlock{raw: raw, band: centralBand(prev, raw, d.bandDepth)}, func(p []byte) error {
					for ; len(p) > 0; p = p[4:] {
						audio = append(audio, float64(math.Float32frombits(le.Uint32(p))))
					}
					return nil
				})
				prev = raw
			}
			amplitude := func(hz float64) float64 {
				var sum complex128
				for i, x := range audio[4800:9600] {
					sum += cmplx.Rect(x, 2*math.Pi*hz*float64(i)/48000)
				}
				return cmplx.Abs(sum) / 2400
			}
			wanted, alias := amplitude(1200), amplitude(2100)
			rejection := 20 * math.Log10((110./128)/alias)
			t.Logf("input %d side %d wanted %.6f blocker rejection %.1f dB", rate, side, wanted, rejection)
			if math.Abs(wanted*128-1) > .08 || rejection < 65 {
				t.Fatal("passband or alias rejection")
			}
		}
	}
}

func TestBandHandoff(t *testing.T) {
	// The first queued blocks, an already active hub and a restarted filter
	// must all agree with continuous local processing for this subscriber.
	const rate = 1000000
	a := defaultAudio()
	a.offset = -26000
	d := newAudio(a, rate, samples{})
	d.useBand(rate)
	ref := newAudio(a, rate, samples{})
	ref.useBand(rate)
	rng := rand.New(rand.NewSource(789))
	var hub centralChannel
	var got, want []byte
	for i := 0; i < 20; i++ {
		raw := make([]byte, 8192)
		rng.Read(raw)
		if i == 7 || i == 15 {
			hub.warm = false
		}
		packet := captureBlock{raw: raw}
		if i > 1 {
			packet.band = hub.next(raw, rate)
		}
		d.processBlock(packet, func(b []byte) error { got = append(got, b...); return nil })
		ref.processBlock(captureBlock{raw: raw}, func(b []byte) error { want = append(want, b...); return nil })
	}
	if len(want) == 0 || !slices.Equal(got, want) || !slices.Equal(d.pending, ref.pending) {
		t.Fatal("band handoff changed audio")
	}
}
