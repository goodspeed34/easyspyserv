package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

// samples describes a single little-endian component. Zero denotes ordinary U8.
type samples struct {
	width    int
	floating bool
}

func (s samples) bytes() int { return max(s.width, 1) }
func (s samples) value(b []byte) float64 {
	if s.floating {
		var x float64
		if s.width == 4 {
			x = float64(math.Float32frombits(le.Uint32(b)))
		} else {
			x = math.Float64frombits(le.Uint64(b))
		}
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return max(-1, min(1, x))
	}
	switch s.width {
	case 2:
		return float64(int16(le.Uint16(b))) / 32768
	case 3:
		return float64(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)) / 2147483648
	case 4:
		return float64(int32(le.Uint32(b))) / 2147483648
	}
	return (float64(b[0]) - 128) / 128
}

type recording struct {
	samples
	offset, length int64
	rate, center   uint32
}

func inspectWave(f *os.File) (recording, error) {
	info, e := f.Stat()
	if e != nil {
		return recording{}, e
	}
	if !info.Mode().IsRegular() {
		return recording{}, errors.New("expected a regular recording file")
	}
	return parseWave(f, info.Size())
}

func parseWave(r io.ReaderAt, size int64) (rec recording, err error) {
	bad := errors.New("invalid or truncated RIFF/RF64 IQ recording")
	var buf [40]byte
	read := func(pos int64, n int) bool { _, e := r.ReadAt(buf[:n], pos); return e == nil }
	if size < 12 || !read(0, 12) || string(buf[8:12]) != "WAVE" {
		return rec, bad
	}
	rf := string(buf[:4]) == "RF64"
	end := int64(le.Uint32(buf[4:])) + 8
	if rf {
		end = size
	} else if string(buf[:4]) != "RIFF" || end > size {
		return rec, bad
	}
	var data64 uint64
	var sizes = map[string][]uint64{}
	for pos := int64(12); pos <= end-8; {
		if !read(pos, 8) {
			return rec, bad
		}
		id := string(buf[:4])
		n := uint64(le.Uint32(buf[4:]))
		if rf && pos == 12 && id != "ds64" {
			return rec, bad
		}
		pos += 8
		if rf && n == math.MaxUint32 {
			if id == "data" {
				n = data64
			} else if entries := sizes[id]; len(entries) > 0 {
				n = entries[0]
				sizes[id] = entries[1:]
			} else {
				return rec, bad
			}
		}
		if n > uint64(end-pos) {
			return rec, bad
		}
		switch id {
		case "ds64":
			if rf {
				if pos != 20 || n < 28 || !read(pos, 28) {
					return rec, bad
				}
				total := le.Uint64(buf[:])
				data64 = le.Uint64(buf[8:])
				count := uint64(le.Uint32(buf[24:]))
				if total > uint64(size-8) || total < 12+n || count > 65536 || 28+12*count > n {
					return rec, bad
				}
				end = int64(total) + 8
				for i := int64(0); i < int64(count); i++ {
					if !read(pos+28+12*i, 12) {
						return rec, bad
					}
					k := string(buf[:4])
					sizes[k] = append(sizes[k], le.Uint64(buf[4:]))
				}
			}
		case "fmt ":
			if rec.rate != 0 || n < 16 || !read(pos, int(min(n, 40))) {
				return rec, bad
			}
			tag := le.Uint16(buf[:])
			bits := le.Uint16(buf[14:])
			rec.rate = le.Uint32(buf[4:])
			if tag == 0xfffe {
				if n < 40 || le.Uint16(buf[16:]) < 22 || !bytes.Equal(buf[26:40], []byte{0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113}) {
					return rec, bad
				}
				tag = le.Uint16(buf[24:])
			}
			if le.Uint16(buf[2:]) != 2 || rec.rate == 0 || rec.rate > 100000000 || le.Uint16(buf[12:]) != bits/4 {
				return rec, fmt.Errorf("expected stereo IQ with a valid sample rate and block alignment")
			}
			if !(tag == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32) || tag == 3 && (bits == 32 || bits == 64)) {
				return rec, fmt.Errorf("unsupported WAVE encoding %d/%d", tag, bits)
			}
			rec.samples = samples{int(bits / 8), tag == 3}
		case "auxi":
			if n >= 36 && read(pos+32, 4) {
				rec.center = le.Uint32(buf[:])
			}
		case "data":
			if rec.rate == 0 || n == 0 || n%uint64(2*rec.bytes()) != 0 {
				return rec, bad
			}
			rec.offset = pos
			rec.length = int64(n)
			return rec, nil
		}
		pos += int64(n)
		if pos < end {
			pos += int64(n & 1)
		}
	}
	return rec, bad
}

// Recording checks metadata before listening. Playback rechecks it on reopen.
func (c *Config) Recording(path string, loop, explicitCenter bool) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	rec, e := inspectWave(f)
	if e != nil {
		return e
	}
	c.Device = "wav"
	c.path = path
	c.loop = loop
	c.rec = rec
	c.Rate = rec.rate
	if !explicitCenter && rec.center != 0 {
		c.Frequency = rec.center
	}
	return nil
}
func (c Config) play(ctx context.Context, out chan<- captureBlock) error {
	f, e := os.Open(c.path)
	if e != nil {
		return e
	}
	defer f.Close()
	rec, e := inspectWave(f)
	if e != nil {
		return e
	}
	if rec != c.rec {
		return errors.New("recording metadata changed")
	}
	r := io.NewSectionReader(f, rec.offset, rec.length)
	stride := 2 * rec.bytes()
	next := time.Now()
	for {
		buf := make([]byte, 4096*stride)
		used := 0
		for used < len(buf) {
			n, e := r.Read(buf[used:])
			used += n
			if e == io.EOF {
				if pos, _ := r.Seek(0, io.SeekCurrent); pos != rec.length {
					return io.ErrUnexpectedEOF
				}
				if !c.loop {
					break
				}
				if int64(used) >= rec.length {
					// Repeat a short recording in memory, retaining phase at block boundaries.
					for used < len(buf) {
						used += copy(buf[used:], buf[used-int(rec.length):used])
					}
					if _, e = r.Seek(int64(used)%rec.length, io.SeekStart); e != nil {
						return e
					}
					break
				}
				if _, e = r.Seek(0, io.SeekStart); e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
		}
		if used == 0 {
			// End marker follows the last block in FIFO order, including shared playback.
			select {
			case out <- captureBlock{}:
			case <-ctx.Done():
				return nil
			}
			<-ctx.Done()
			return nil
		}
		next = next.Add(time.Second * time.Duration(used/stride) / time.Duration(c.Rate))
		if d := time.Until(next); d > 0 {
			timer := time.NewTimer(d)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil
			}
		}
		select {
		case out <- captureBlock{raw: buf[:used]}:
		case <-ctx.Done():
			return nil
		}
	}
}
