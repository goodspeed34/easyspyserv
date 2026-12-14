package spyproto

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	Version     = 0x020006a4
	MaxPayload  = 1 << 20
	Hello       = 0
	Get         = 1
	Set         = 2
	Ping        = 3
	Status      = 0
	IQ          = 1
	AF          = 2
	FFT         = 4
	DeviceInfo  = 0
	Sync        = 1
	Pong        = 2
	Setting     = 3
	IQ16        = 101
	AF16        = 201
	FFT8        = 301
	StreamMask  = 0
	Enable      = 1
	IQFormat    = 100
	IQCenter    = 101
	FFTCenter   = 201
	AFFormat    = 0x45530001
	AFRate      = 0x45530002
	AFSideband  = 0x45530003
	IQRate      = 0x45530101
	AFBandwidth = 0x45530005
	AFOffset    = 0x45530004
	I16         = 2
	USB         = 1
	LSB         = 2
)

// Reader reads one header and then one payload into caller-owned storage.
type Reader struct {
	Input   io.Reader
	scratch [20]byte
}

func (r *Reader) ReadHeader() (Header, error) {
	var h Header
	if _, err := io.ReadFull(r.Input, r.scratch[:]); err != nil {
		return h, err
	}
	le := binary.LittleEndian
	b := r.scratch[:]
	h = Header{le.Uint32(b), le.Uint32(b[4:]), le.Uint32(b[8:]), le.Uint32(b[12:]), le.Uint32(b[16:])}
	if h.Version>>24 != 2 || h.Length > MaxPayload {
		return h, fmt.Errorf("invalid frame header %+v", h)
	}
	return h, nil
}
func (r *Reader) ReadPayload(h Header, dst []byte) ([]byte, error) {
	if h.Length > MaxPayload {
		return nil, fmt.Errorf("oversize payload %d", h.Length)
	}
	if cap(dst) < int(h.Length) {
		dst = make([]byte, h.Length)
	}
	dst = dst[:h.Length]
	_, err := io.ReadFull(r.Input, dst)
	return dst, err
}

type Device struct{ Model, Serial, Rate, Bandwidth, Stages, GainStages, Gain, Low, High, Bits, MinDecimation, ForcedFormat uint32 }
type ClientSync struct{ Control, Gain, Center, IQCenter, FFTCenter, IQLow, IQHigh, FFTLow, FFTHigh uint32 }

func DecodeStatus(b []byte, v any) error {
	if len(b) != binary.Size(v) {
		return fmt.Errorf("invalid status size %d for %T", len(b), v)
	}
	err := binary.Read(bytes.NewReader(b), binary.LittleEndian, v)
	return err
}
