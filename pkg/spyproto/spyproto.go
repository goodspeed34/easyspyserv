// Package spyproto provides SpyServer v2 client framing and a synthetic peer.
package spyproto

import (
	"easyspyserv/internal/server"
	"encoding/binary"
	"fmt"
	"io"
	"net"
)

// ServeTone runs one session with the built-in synthetic IQ source.
func ServeTone(c net.Conn, hz uint32) error {
	return (server.Config{Device: "tone", Rate: 192000, Frequency: hz}).Serve(c)
}

type Command struct {
	ID   uint32
	Body []uint32
}

func (c Command) Write(w io.Writer) error {
	if len(c.Body) > 64 {
		return fmt.Errorf("command exceeds 256 bytes")
	}
	return binary.Write(w, binary.LittleEndian, append([]uint32{c.ID, uint32(4 * len(c.Body))}, c.Body...))
}

type Header struct{ Version, Kind, Stream, Sequence, Length uint32 }
type Frame struct {
	Header
	Payload []byte
}

func ReadFrame(r io.Reader, maxBytes uint32) (Frame, error) {
	reader := Reader{Input: r}
	h, err := reader.ReadHeader()
	if err != nil {
		return Frame{}, err
	}
	if h.Length > maxBytes {
		return Frame{}, fmt.Errorf("payload exceeds %d bytes", maxBytes)
	}
	b, err := reader.ReadPayload(h, nil)
	return Frame{h, b}, err
}
