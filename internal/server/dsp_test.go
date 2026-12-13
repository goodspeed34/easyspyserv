package server

import (
	"bytes"
	"context"
	"math"
	"math/cmplx"
	"math/rand"
	"slices"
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
			want := encode(nil, b[:len(b)>>d], format)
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

func TestToneContinuity(t *testing.T) {
	for _, rate := range []uint32{2400000, 20000000, 1234567} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		q := make(chan captureBlock)
		done := make(chan error, 1)
		go func() { done <- tone(ctx, q, rate) }()
		for block := 0; block < 5; block++ {
			select {
			case packet := <-q:
				b := packet.raw
				for j := 0; j < 4096; j++ {
					phase := (block*4096 + j) * 10000 % int(rate)
					z := cmplx.Rect(90, 2*math.Pi*float64(phase)/float64(rate))
					if b[2*j] != byte(128+real(z)) || b[2*j+1] != byte(128+imag(z)) {
						t.Errorf("rate %d block %d sample %d", rate, block, j)
						break
					}
				}
			case <-ctx.Done():
				t.Error("tone timed out")
			}
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("tone failed to stop")
		}
	}
}

func TestFullRateIQ(t *testing.T) {
	for _, src := range []samples{{}, {width: 2}, {width: 3}, {width: 4}, {width: 4, floating: true}} {
		c := channel{input: src}
		c.tune(0, 2400000)
		block := make([]byte, 512*src.bytes())
		for i := range block {
			block[i] = byte(i * 37)
		}
		for _, format := range []uint32{4, 1, 3, 2, 4} {
			var want []byte
			for i := 0; i < len(block); i += src.bytes() {
				want = appendPCM(want, src.value(block[i:]), format)
			}
			got := c.iq(block, format)
			if !bytes.Equal(got, want) {
				t.Fatalf("input %+v format %d", src, format)
			}
			if format < 4 && int(format) == src.bytes() && &got[0] != &block[0] {
				t.Fatal("copied matching PCM")
			}
		}
	}
}

func TestSpectrumSkippedBlock(t *testing.T) {
	now := time.Unix(1, 0)
	block := make([]byte, 8192)
	for i := range block {
		block[i] = byte(i*i + 3*i)
	}
	for _, depth := range []uint32{0, 2} {
		s := spectrum{width: 1024, span: 100, next: now.Add(time.Second)}
		s.depth = depth
		s.tune(12500, 2400000)
		ref := s
		ref.filter(block)
		if s.frame(block, now) != nil {
			t.Fatal("early frame")
		}
		if depth == 0 && s.scratch != nil {
			t.Fatal("decoded skipped block")
		}
		now = now.Add(time.Second)
		if got, want := s.frame(block, now), ref.frame(block, now); len(got) != 1024 || !bytes.Equal(got, want) {
			t.Fatalf("depth %d", depth)
		}
	}
}

func TestSpectrumAdvance(t *testing.T) {
	rng := rand.New(rand.NewSource(123))
	for depth := uint32(1); depth <= maxStages; depth++ {
		for _, offset := range []int64{0, -12345} {
			s := spectrum{}
			s.depth = depth
			s.tune(offset, 2400000)
			ref := s.channel
			for _, n := range []int{4096, 1001, 11, 8192, 4095, 4096} {
				block := make([]byte, 2*n)
				rng.Read(block)
				s.advance(block)
				ref.filter(block)
				rng.Read(block)
				got, want := s.filter(block), ref.filter(block)
				if !slices.Equal(got, want) || s.osc != ref.osc {
					t.Fatalf("depth %d offset %d size %d", depth, offset, n)
				}
			}
		}
	}
}

func TestHalfBandReference(t *testing.T) {
	var f halfBand
	rng := rand.New(rand.NewSource(234))
	var history [64]complex128
	p := 0
	for _, size := range []int{2, 30, 32, 34, 62, 64, 510, 512, 514, 4096, 12} {
		block := make([]complex128, size)
		for i := range block {
			block[i] = complex(rng.Float64(), rng.Float64())
		}
		want := make([]complex128, size/2)
		for i := range want {
			p = (p + 2) & 63
			history[(p-1)&63], history[p] = block[2*i], block[2*i+1]
			y := history[(p-31)&63] * .5
			for k, a := range taps {
				z := history[(p-2*k)&63] + history[(p-62+2*k)&63]
				y += complex(real(z)*a, imag(z)*a)
			}
			want[i] = y
		}
		if !slices.Equal(f.down(block), want) {
			t.Fatalf("size %d", size)
		}
	}
}

func TestIntegerConversion(t *testing.T) {
	rng := rand.New(rand.NewSource(345))
	for width := 2; width <= 4; width++ {
		src := samples{width: width}
		data := make([]byte, 65536*width)
		rng.Read(data)
		for i := 0; i < 65536; i++ {
			if width == 2 || i < 256 {
				le.PutUint16(data[(i+1)*width-2:], uint16(i))
			}
		}
		for i, v := range []uint32{0, 0x7fffffff, 0x80000000, 0xffffffff, 0x00800000, 0xff800000, 0x00008000, 0xffff8000, 0x80, 0xffffff80} {
			var tmp [4]byte
			le.PutUint32(tmp[:], v)
			if width > 2 {
				copy(data[(i+256)*width:], tmp[4-width:])
			}
		}
		c := channel{input: src}
		for format := uint32(1); format <= 4; format++ {
			var want []byte
			for i := 0; i < len(data); i += width {
				want = appendPCM(want, src.value(data[i:]), format)
			}
			if !bytes.Equal(c.iq(data, format), want) {
				t.Fatalf("width %d format %d", width, format)
			}
		}
	}
}

func TestFloatIQSanitizing(t *testing.T) {
	c := channel{input: samples{width: 4, floating: true}}
	block := words(0x80000000, 0, 0x3f800000, 0xbf800000, 1, 0x80000001)
	if got := c.iq(block, 4); &got[0] != &block[0] {
		t.Fatal("copied normalized float data")
	}
	block = append(block, words(0x7fc00000, 0xff800000, 0x40000000, 0xc0000000)...)
	want := append(bytes.Clone(block[:24]), words(0, 0, 0x3f800000, 0xbf800000)...)
	original := bytes.Clone(block)
	if !bytes.Equal(c.iq(block, 4), want) || !bytes.Equal(block, original) {
		t.Fatal("float sanitizing")
	}
}

func TestDecodeU8Tails(t *testing.T) {
	var c channel
	for n := 1; n <= 263; n++ {
		b := make([]byte, 2*n+1)
		for i := range b {
			b[i] = byte(79 * i)
		}
		// Deliberately unaligned, including lengths beyond the vector boundary.
		x := c.filter(b[1:])
		for i, z := range x {
			if z != complex(c.input.value(b[2*i+1:]), c.input.value(b[2*i+2:])) {
				t.Fatalf("size %d index %d", n, i)
			}
		}
	}
}
