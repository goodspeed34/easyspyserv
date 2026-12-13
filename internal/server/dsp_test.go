package server

import (
	"bytes"
	"math"
	"math/cmplx"
	"testing"
	"time"
)

func TestHalfBand(t *testing.T) {
	for _, freq := range []float64{.1, .2, .30, .4} {
		var f halfBand
		x := make([]complex128, 4096)
		for i := range x {
			x[i] = cmplx.Rect(1, 2*math.Pi*freq*float64(i))
		}
		y := f.down(x)
		var power float64
		for _, z := range y[64:] {
			power += cmplx.Abs(z) * cmplx.Abs(z)
		}
		db := 10 * math.Log10(power/float64(len(y)-64))
		t.Logf("%.2f Fs: %.2f dB", freq, db)
		if freq < .25 && math.Abs(db) > .01 || freq > .25 && db > -65 {
			t.Fatal(db)
		}
	}
}
func TestDecimation(t *testing.T) {
	b := bytes.Repeat([]byte{192, 64}, 4096)
	for d := uint32(1); d <= maxStages; d++ {
		for format := uint32(1); format <= 4; format++ {
			c := channel{depth: d}
			c.iq(b, format)
			got := c.iq(b, format)
			want := encode(b[:len(b)>>d], format)
			if !bytes.Equal(got, want) {
				t.Fatalf("depth %d format %d", d, format)
			}
		}
	}
}
func TestSpectrum(t *testing.T) {
	now := time.Now()
	for _, w := range []int{100, 1024, 1453, 32768} {
		for _, sign := range []int{-1, 1} {
			s := spectrum{width: w, span: 100}
			b := bytes.Repeat([]byte{192, 128, 128, byte(128 + 64*sign), 64, 128, 128, byte(128 - 64*sign)}, 1024)
			var p []byte
			for i := 0; i < 8 && p == nil; i++ {
				p = s.frame(b, now)
			}
			if len(p) != w {
				t.Fatal(len(p))
			}
			peak := (2 + sign) * w / 4
			if p[peak] != 240 || p[(2-sign)*w/4] != 0 {
				t.Fatal(w, peak, p[peak])
			}
			if s.frame(b, now) != nil {
				t.Fatal("unpaced spectrum")
			}
		}
	}
}
func FuzzRead(f *testing.F) {
	f.Add(words(2, 8, 102, 1))
	f.Add(words(0, 257))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, e := read(bytes.NewReader(b))
		if e == nil && (len(c.body) > 256 || len(b) < 8+len(c.body)) {
			t.Fatal("invalid frame accepted")
		}
	})
}
