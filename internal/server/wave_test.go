package server

import (
	"bytes"
	"math"
	"os"
	"runtime"
	"testing"
)

func rfHeader(length uint64) []byte {
	var h bytes.Buffer
	h.WriteString("RF64\xff\xff\xff\xffWAVEds64")
	h.Write(words(28))
	for _, v := range []uint64{length + 72, length, length / 4} {
		h.Write(le.AppendUint64(nil, v))
	}
	h.Write(words(0))
	h.WriteString("fmt ")
	h.Write(words(16, 2<<16|1, 48000, 192000, 16<<16|4))
	h.WriteString("data\xff\xff\xff\xff")
	return h.Bytes()
}
func TestLargeRF64(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sparse file test on Linux")
	}
	const length = 1<<32 + 4096
	f, e := os.CreateTemp(t.TempDir(), "*.rf64")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if _, e = f.Write(rfHeader(length)); e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(80 + length); e != nil {
		t.Fatal(e)
	}
	rec, e := inspectWave(f)
	if e != nil || rec.offset != 80 || rec.length != length || rec.rate != 48000 {
		t.Fatal(rec, e)
	}
}
func TestMalformedRF64(t *testing.T) {
	for _, n := range []uint64{0, 1, 8, math.MaxUint64} {
		b := append(rfHeader(n), 0, 0, 0, 0)
		if _, e := parseWave(bytes.NewReader(b), int64(len(b))); e == nil {
			t.Fatal(n)
		}
	}
}
func TestFloatIQ(t *testing.T) {
	s := samples{8, true}
	for _, v := range []float64{math.Inf(1), math.NaN(), math.Inf(-1)} {
		if s.value(le.AppendUint64(nil, math.Float64bits(v))) != 0 {
			t.Fatal(v)
		}
	}
}
func FuzzWave(f *testing.F) {
	f.Add(append(rfHeader(4), 1, 2, 3, 4))
	f.Fuzz(func(t *testing.T, b []byte) {
		rec, e := parseWave(bytes.NewReader(b), int64(len(b)))
		if e == nil && (rec.length <= 0 || rec.offset+rec.length > int64(len(b)) || rec.length%int64(2*rec.bytes()) != 0) {
			t.Fatal(rec)
		}
	})
}
