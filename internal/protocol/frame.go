package protocol

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	Magic          = 0x4c42
	Version        = 1
	HeaderSize     = 13
	MaxPayload     = 1 << 20
	FlagFIN        = 1
	FlagCompressed = 2
	// FlagMore continues a clipboard payload in the next frame of the same type.
	FlagMore = 4
)

type MessageType byte

const (
	MsgHello MessageType = iota + 1
	MsgPairReq
	MsgPairAck
	MsgClipText
	MsgClipImage
	MsgFileOffer
	MsgFileAccept
	MsgFileChunk
	MsgFileComplete
	MsgPing
	MsgError
	MsgPong = MsgPing
)

type Frame struct {
	Type     MessageType
	Flags    byte
	StreamID uint32
	Payload  []byte
}

func (f Frame) Validate() error { return f.validate(uint64(len(f.Payload))) }

func (f Frame) validate(size uint64) error {
	if size > MaxPayload {
		return errors.New("frame exceeds 1 MiB")
	}
	if f.Type < MsgHello || f.Type > MsgError || f.Flags & ^byte(FlagFIN|FlagCompressed|FlagMore) != 0 {
		return errors.New("unknown frame type or flags")
	}
	if f.Flags&FlagMore != 0 && f.Type != MsgClipText && f.Type != MsgClipImage {
		return errors.New("unexpected continuation flag")
	}
	if f.Type != MsgError && (f.Type >= MsgFileOffer && f.Type <= MsgFileComplete) != (f.StreamID != 0) {
		return errors.New("invalid stream ID for frame type")
	}
	return nil
}

func ReadFrame(r io.Reader) (Frame, error) {
	var h [HeaderSize]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return Frame{}, err
	}
	if binary.BigEndian.Uint16(h[:2]) != Magic || h[2] != Version {
		return Frame{}, errors.New("invalid frame magic or version")
	}
	f := Frame{Type: MessageType(h[3]), Flags: h[4], StreamID: binary.BigEndian.Uint32(h[5:9])}
	size := binary.BigEndian.Uint32(h[9:])
	if err := f.validate(uint64(size)); err != nil {
		return Frame{}, err
	}
	f.Payload = make([]byte, size)
	if _, err := io.ReadFull(r, f.Payload); err != nil {
		return Frame{}, err
	}
	return f, nil
}

func WriteFrame(w io.Writer, f Frame) error {
	if err := f.Validate(); err != nil {
		return err
	}
	var h [HeaderSize]byte
	binary.BigEndian.PutUint16(h[:2], Magic)
	h[2], h[3], h[4] = Version, byte(f.Type), f.Flags
	binary.BigEndian.PutUint32(h[5:9], f.StreamID)
	binary.BigEndian.PutUint32(h[9:], uint32(len(f.Payload)))
	for _, part := range [][]byte{h[:], f.Payload} {
		if len(part) == 0 {
			continue
		}
		n, err := w.Write(part)
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
	}
	return nil
}
