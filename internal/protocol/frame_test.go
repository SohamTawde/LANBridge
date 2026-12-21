package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestWireFormat(t *testing.T) {
	var b bytes.Buffer
	f := Frame{Type: MsgFileChunk, Flags: FlagFIN, StreamID: 0x01020304, Payload: []byte("go")}
	if err := WriteFrame(&b, f); err != nil {
		t.Fatal(err)
	}
	wire := []byte{0x4c, 0x42, 1, 8, 1, 1, 2, 3, 4, 0, 0, 0, 2, 'g', 'o'}
	if !bytes.Equal(b.Bytes(), wire) {
		t.Fatalf("%x", b.Bytes())
	}
	if err := WriteFrame(&b, Frame{Type: MsgPing}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFrame(&b)
	if err != nil || got.Type != f.Type || got.Flags != f.Flags || got.StreamID != f.StreamID || !bytes.Equal(got.Payload, f.Payload) {
		t.Fatal(got, err)
	}
	if got, err = ReadFrame(&b); err != nil || got.Type != MsgPing || b.Len() != 0 {
		t.Fatal(got, err)
	}
}

func TestRejectMalformed(t *testing.T) {
	base := []byte{0x4c, 0x42, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	for _, i := range []int{0, 2, 3, 4, 8} {
		h := bytes.Clone(base)
		h[i] = 255
		if _, err := ReadFrame(bytes.NewReader(h)); err == nil {
			t.Errorf("accepted invalid byte at %d", i)
		}
	}
	binary.BigEndian.PutUint32(base[9:], MaxPayload+1)
	if _, err := ReadFrame(bytes.NewReader(base)); err == nil || errors.Is(err, io.EOF) {
		t.Fatal("size guard", err)
	}
	binary.BigEndian.PutUint32(base[9:], 2)
	if _, err := ReadFrame(bytes.NewReader(append(base, 'a'))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if err := WriteFrame(io.Discard, Frame{Type: MsgHello, Payload: make([]byte, MaxPayload+1)}); err == nil {
		t.Fatal("accepted oversized write")
	}
}

func TestChunkOwnership(t *testing.T) {
	data := bytes.Repeat([]byte{7}, FileChunkSize+12)
	src := Frame{Type: MsgFileChunk, StreamID: 1, Payload: data}
	var wire bytes.Buffer
	if err := WriteFrame(&wire, src); err != nil {
		t.Fatal(err)
	}
	incoming, err := ReadFrame(&wire)
	if err != nil {
		t.Fatal(err)
	}
	outgoing := incoming.Clone()
	defer outgoing.Release()
	alias := incoming
	incoming.Release()
	alias.Release()
	first := src.Clone()
	defer first.Release()
	second := src.Clone()
	defer second.Release()
	first.Payload[0] = 42
	if second.Payload[0] != 7 || !bytes.Equal(outgoing.Payload, data) || data[0] != 7 {
		t.Fatal("independent chunks shared live storage")
	}
}
