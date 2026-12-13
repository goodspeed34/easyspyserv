package server

import (
	"bytes"
	"fmt"
	"math"
	"math/cmplx"
	"math/rand"
	"slices"
	"testing"
	"time"
)

func TestDDCClock(t *testing.T) {
	for _, tc := range []struct{ input, key, value uint32 }{
		{1000000, iqDivisor, 3}, {5000000, iqDivisor, 5}, {1000000, iqDivisor, 15},
		{1000000, iqRate, 70000}, {5000000, iqRate, 70000}, {5000000, iqRate, 80000},
		{1234567, iqRate, 48001}, {1000000, iqRate, 999999}, {1000000, iqDivisor, 4095},
	} {
		var c, whole channel
		for _, ch := range []*channel{&c, &whole} {
			if err := ch.setDDC(tc.key, tc.value, tc.input); err != nil {
				t.Fatal(err)
			}
		}
		raw := make([]byte, 2*32651)
		rand.New(rand.NewSource(117)).Read(raw)
		var got []complex128
		for pos, i := 0, 0; pos < len(raw)/2; i++ {
			n := min([]int{1, 3, 511, 15, 4096, 4077, 117}[i%7], len(raw)/2-pos)
			got = append(got, c.filter(raw[2*pos:2*(pos+n)])...)
			pos += n
			count := int(uint64(pos) * uint64(tc.value) / uint64(tc.input))
			if tc.key == iqDivisor {
				count = pos / int(tc.value)
			}
			if len(got) != count {
				t.Fatalf("%v got %d after %d inputs want %d", tc, len(got), pos, count)
			}
		}
		if !slices.Equal(got, whole.filter(raw)) {
			t.Fatalf("%v block boundary changed output", tc)
		}
	}
}

func TestDDCResponse(t *testing.T) {
	for _, rate := range []uint32{1000000, 5000000} {
		for _, out := range []uint32{70000, 80000, 73123} {
			c := channel{input: samples{width: 4, floating: true}}
			if err := c.setDDC(iqRate, out, rate); err != nil {
				t.Fatal(err)
			}
			const offset = -65000
			c.tune(offset, rate)
			var signal []complex128
			for j := 0; len(signal) < 8192; j++ {
				block := make([]byte, 0, 4096*8)
				for i := 0; i < 4096; i++ {
					angle := 2 * math.Pi * float64(j*4096+i) / float64(rate)
					// Equal amplitude blocker would fold directly onto -0.3 of the output rate.
					z := cmplx.Rect(.4, angle*(offset+.43*float64(out))) + cmplx.Rect(.4, angle*(offset+.7*float64(out)))
					block = appendPCM(block, real(z), 4)
					block = appendPCM(block, imag(z), 4)
				}
				signal = append(signal, c.filter(block)...)
			}
			amp := func(f float64) float64 {
				var sum complex128
				for i, z := range signal[2000:8000] {
					sum += z * cmplx.Rect(1, -2*math.Pi*float64(i)*f)
				}
				return cmplx.Abs(sum) / 6000
			}
			pass, alias := amp(.43), amp(-.3)
			db := 20 * math.Log10(alias/pass)
			t.Logf("%d to %d pass %.6f alias %.1f dBc", rate, out, pass, db)
			if math.Abs(pass-.4) > .004 || db > -70 {
				t.Fatal("bad DDC response")
			}
		}
	}
}

func TestDDCLimitsAndLegacy(t *testing.T) {
	var c channel
	for _, tc := range [][2]uint32{{iqRate, 1000001}, {iqRate, 244}, {iqDivisor, 4097}} {
		if c.setDDC(tc[0], tc[1], 1000000) == nil {
			t.Fatal(tc)
		}
	}
	for stage := uint32(0); stage <= 12; stage++ {
		legacy := channel{depth: stage}
		legacy.tune(-10000, 1000000)
		if err := c.setDDC(iqDivisor, 1<<stage, 1000000); err != nil {
			t.Fatal(err)
		}
		c.tune(-10000, 1000000)
		raw := bytes.Repeat([]byte{201, 129}, 4096)
		if c.converter != nil || !bytes.Equal(c.iq(raw, 2), legacy.iq(raw, 2)) {
			t.Fatal(stage)
		}
	}
	if err := c.setDDC(iqRate, 70000, 1000000); err != nil {
		t.Fatal(err)
	}
	c.tune(600000, 1000000)
	if c.offset != 465000 {
		t.Fatal(c.offset)
	}
	if err := c.setDDC(iqDivisor, 0, 1000000); err != nil || !c.passthrough() || c.offset != 0 {
		t.Fatal("reset")
	}
}

func TestDDCSpectrumSkip(t *testing.T) {
	var s, ref spectrum
	for _, v := range []*spectrum{&s, &ref} {
		v.width = 1024
		v.span = 100
		if err := v.setDDC(fftDivisor, 3, 1000000); err != nil {
			t.Fatal(err)
		}
		v.tune(-2000, 1000000)
	}
	rng := rand.New(rand.NewSource(7))
	block := make([]byte, 8192)
	now := time.Unix(2, 0)
	s.next = now.Add(time.Second)
	for i := 0; i < 10; i++ {
		rng.Read(block)
		s.frame(block, now)
		ref.filter(block)
	}
	now = now.Add(time.Second)
	a, b := s.frame(block, now), ref.frame(block, now)
	if len(a) != 1024 || !bytes.Equal(a, b) {
		t.Fatal("skipping broke DDC history")
	}
}

func BenchmarkDDC(b *testing.B) {
	for _, tc := range [][2]uint32{{1000000, 70000}, {5000000, 70000}, {5000000, 80000}, {1000000, 333333}} {
		b.Run(fmt.Sprintf("%d-%d", tc[0], tc[1]), func(b *testing.B) {
			var c channel
			if err := c.setDDC(iqRate, tc[1], tc[0]); err != nil {
				b.Fatal(err)
			}
			c.tune(-65000, tc[0])
			block := make([]byte, 8192)
			c.iq(block, 2)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				c.iq(block, 2)
			}
		})
	}
}
