package server

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func BenchmarkIQ(b *testing.B) {
	for _, tc := range []struct {
		name          string
		width         int
		format, depth uint32
	}{
		{"PCM16", 2, 2, 0}, {"PCM24", 3, 3, 0}, {"U8toS16", 1, 2, 0}, {"TunedU8", 1, 2, 2},
		{"PCM16toFloat", 2, 4, 0}, {"PCM16toU8", 2, 1, 0}, {"U8toFloat", 1, 4, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			c := channel{input: samples{width: tc.width}, depth: tc.depth}
			c.tune(10000, 2400000)
			block := make([]byte, 8192*tc.width)
			for i := range block {
				block[i] = byte(i)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if len(c.iq(block, tc.format)) != 8192*int(tc.format)>>tc.depth {
					b.Fatal("length")
				}
			}
		})
	}
}

func BenchmarkSpectrum(b *testing.B) {
	s := spectrum{width: 1024, span: 100}
	block := make([]byte, 8192)
	now := time.Unix(1, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.frame(block, now)
		now = now.Add(4096 * time.Second / 2400000)
	}
}

func BenchmarkAudio(b *testing.B) {
	for _, rate := range []uint32{48000, 2400000} {
		b.Run(fmt.Sprint(rate), func(b *testing.B) {
			d := newAudio(defaultAudio(), rate, samples{})
			block := make([]byte, 8192)
			for i := range block {
				block[i] = byte(i * 17)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := d.process(block, func([]byte) error { return nil }); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
func BenchmarkTunedSpectrum(b *testing.B) {
	s := spectrum{width: 1024, span: 100}
	s.depth = 2
	s.tune(12500, 2400000)
	block := make([]byte, 8192)
	now := time.Unix(1, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.frame(block, now)
		now = now.Add(4096 * time.Second / 2400000)
	}
}

func BenchmarkAudioStart(b *testing.B) {
	for i := 0; i < b.N; i++ {
		d := newAudio(defaultAudio(), 48000, samples{})
		if d.num == 0 {
			b.Fatal("rate")
		}
	}
}

func BenchmarkFloatIQ(b *testing.B) {
	block := make([]byte, 8192*4)
	for i := 0; i < 8192; i++ {
		le.PutUint32(block[i*4:], math.Float32bits(float32(i-4096)/4096))
	}
	c := channel{input: samples{width: 4, floating: true}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if len(c.iq(block, 4)) != len(block) {
			b.Fatal("length")
		}
	}
}

// BenchmarkSkimmer measures the DSP for one IQ and four USB clients per
// 4096-pair input block. tests/skimmer.py covers scheduling and TCP as well.
func BenchmarkSkimmer(b *testing.B) {
	for _, rate := range []uint32{1000000, 5000000} {
		b.Run(fmt.Sprint(rate), func(b *testing.B) {
			iq := channel{depth: 3}
			if rate == 5000000 {
				iq.depth = 6
			}
			iq.tune(-65000, rate)
			var central centralChannel
			var audio []*audioDSP
			for _, offset := range []int32{-26000, -20000, -10000, -4400} {
				a := defaultAudio()
				a.width = 3000
				a.offset = offset
				d := newAudio(a, rate, samples{})
				d.useBand(rate)
				audio = append(audio, d)
			}
			block := make([]byte, 8192)
			for i := range block {
				block[i] = byte(i * 17)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				iq.iq(block, 2)
				packet := captureBlock{raw: block, band: central.next(block, rate)}
				for _, a := range audio {
					if err := a.processBlock(packet, func([]byte) error { return nil }); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

// BenchmarkSkimmer70k measures one 70 kS/s complex IQ stream and four 48 kHz
// USB AF streams with 3 kHz bandwidth from a 1 MS/s U8 capture.
func BenchmarkSkimmer70k(b *testing.B) {
	const rate = 1_000_000
	iq := channel{input: samples{width: 1}}
	iq.tune(-65_000, rate)
	if err := iq.setDDC(iqRate, 70_000, rate); err != nil {
		b.Fatal(err)
	}
	var central centralChannel
	audio := make([]*audioDSP, 0, 4)
	for _, offset := range []int32{-26_000, -20_000, -10_000, -4_400} {
		a := defaultAudio()
		a.width = 3_000
		a.offset = offset
		d := newAudio(a, rate, samples{width: 1})
		d.useBand(rate)
		audio = append(audio, d)
	}
	block := make([]byte, 8192)
	for i := range block {
		block[i] = byte(i * 17)
	}
	emit := func([]byte) error { return nil }
	b.ReportAllocs()
	b.SetBytes(int64(len(block)))
	b.ResetTimer()
	var iqClock uint64
	for i := 0; i < b.N; i++ {
		iqClock += 4096 * 70_000
		want := int(iqClock / rate)
		iqClock %= rate
		if got := len(iq.iq(block, 2)); got != want*4 {
			b.Fatalf("IQ block has %d bytes, want %d", got, want*4)
		}
		packet := captureBlock{raw: block, band: central.next(block, rate)}
		for _, d := range audio {
			if err := d.processBlock(packet, emit); err != nil {
				b.Fatal(err)
			}
		}
	}
}
