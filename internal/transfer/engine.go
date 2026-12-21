// Package transfer streams files on individual authenticated LANBridge streams.
package transfer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/soham/lanbridge/internal/protocol"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

const ChunkSize = protocol.FileChunkSize

var buffers = sync.Pool{New: func() any { b := make([]byte, ChunkSize+12); return &b }}

type Offer struct {
	ID   string `json:"transfer_id"`
	Name string `json:"file_name"`
	Size int64  `json:"size_bytes"`
	Hash string `json:"sha256"`
}
type decision struct {
	ID       string `json:"transfer_id"`
	Accepted bool   `json:"accepted"`
}
type complete struct {
	ID       string `json:"transfer_id"`
	Verified bool   `json:"verified_sha256"`
}

// Stream receives only frames for ID, in wire order. Closing In signals disconnect.
type Stream struct {
	ID   uint32
	In   <-chan protocol.Frame
	Send func(context.Context, protocol.Frame) error
}

func (s Stream) next(ctx context.Context) (protocol.Frame, error) {
	select {
	case <-ctx.Done():
		return protocol.Frame{}, ctx.Err()
	case f, ok := <-s.In:
		if !ok {
			return f, io.ErrUnexpectedEOF
		}
		if f.StreamID != s.ID {
			return f, errors.New("unexpected stream")
		}
		return f, nil
	}
}
func (s Stream) message(ctx context.Context, t protocol.MessageType, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.Send(ctx, protocol.Frame{Type: t, StreamID: s.ID, Payload: b})
}
func (s Stream) expect(ctx context.Context, t protocol.MessageType, v any) error {
	f, e := s.next(ctx)
	if e != nil {
		return e
	}
	if f.Type != t {
		return errors.New("unexpected transfer message")
	}
	return json.Unmarshal(f.Payload, v)
}
func SendFile(ctx context.Context, s Stream, path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return errors.New("expected a regular file")
	}
	buf := buffers.Get().(*[]byte)
	defer buffers.Put(buf)
	h := sha256.New()
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := f.Read((*buf)[12:])
		h.Write((*buf)[12 : 12+n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	var id [16]byte
	if _, e = rand.Read(id[:]); e != nil {
		return e
	}
	o := Offer{hex.EncodeToString(id[:]), filepath.Base(path), st.Size(), hex.EncodeToString(h.Sum(nil))}
	if e = s.message(ctx, protocol.MsgFileOffer, o); e != nil {
		return e
	}
	var d decision
	if e = s.expect(ctx, protocol.MsgFileAccept, &d); e != nil {
		return e
	}
	if d.ID != o.ID || !d.Accepted {
		return errors.New("file offer declined")
	}
	for offset := int64(0); offset < o.Size; {
		n, e := io.ReadFull(f, (*buf)[12:12+min(int64(ChunkSize), o.Size-offset)])
		if e != nil {
			return e
		}
		b := (*buf)[:12+n]
		binary.BigEndian.PutUint64(b, uint64(offset))
		binary.BigEndian.PutUint32(b[8:], crc32.ChecksumIEEE(b[12:]))
		if e = s.Send(ctx, protocol.Frame{Type: protocol.MsgFileChunk, StreamID: s.ID, Payload: b}); e != nil {
			return e
		}
		offset += int64(n)
	}
	var ack complete
	if e = s.expect(ctx, protocol.MsgFileComplete, &ack); e != nil {
		return e
	}
	if ack.ID != o.ID || !ack.Verified {
		return errors.New("receiver did not verify file")
	}
	return nil
}
func SafeName(name string) bool {
	return name != "" && len(name) <= 240 && filepath.IsLocal(name) && filepath.Base(name) == name && name != "." && !strings.ContainsAny(name, "/\\:<>|\"?*") && !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") && strings.IndexFunc(name, unicode.IsControl) < 0
}

// ReceiveFile handles one offer from a trusted peer, publishing only verified bytes.
func ReceiveFile(ctx context.Context, s Stream, dir string, limit int64, approve func(context.Context, Offer) bool) (string, error) {
	var o Offer
	if e := s.expect(ctx, protocol.MsgFileOffer, &o); e != nil {
		return "", e
	}
	digest, e := hex.DecodeString(o.Hash)
	id, idErr := hex.DecodeString(o.ID)
	allowed := e == nil && len(digest) == sha256.Size && idErr == nil && len(id) == 16 && SafeName(o.Name) && o.Size >= 0 && (o.Size <= limit || approve != nil && approve(ctx, o))
	if !allowed {
		e = s.message(ctx, protocol.MsgFileAccept, decision{o.ID, false})
		if e != nil {
			return "", e
		}
		return "", errors.New("file offer declined")
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	part, e := os.CreateTemp(dir, ".lanbridge-*.part")
	if e != nil {
		return "", e
	}
	defer os.Remove(part.Name())
	defer part.Close()
	if e = s.message(ctx, protocol.MsgFileAccept, decision{o.ID, true}); e != nil {
		return "", e
	}
	h := sha256.New()
	for offset := int64(0); offset < o.Size; {
		f, e := s.next(ctx)
		if e != nil {
			return "", e
		}
		b := f.Payload
		if f.Type != protocol.MsgFileChunk || len(b) <= 12 || len(b) > ChunkSize+12 || int64(len(b)-12) > o.Size-offset || binary.BigEndian.Uint64(b) != uint64(offset) || binary.BigEndian.Uint32(b[8:]) != crc32.ChecksumIEEE(b[12:]) {
			f.Release()
			return "", errors.New("invalid file chunk")
		}
		if _, e = part.Write(b[12:]); e != nil {
			f.Release()
			return "", e
		}
		h.Write(b[12:])
		offset += int64(len(b) - 12)
		f.Release()
	}
	if hex.EncodeToString(h.Sum(nil)) != o.Hash {
		s.message(ctx, protocol.MsgFileComplete, complete{o.ID, false})
		return "", errors.New("file digest mismatch")
	}
	if e = part.Sync(); e != nil {
		return "", e
	}
	if e = part.Close(); e != nil {
		return "", e
	}
	path, e := Publish(part.Name(), dir, o.Name)
	if e != nil {
		return "", e
	}
	return path, s.message(ctx, protocol.MsgFileComplete, complete{o.ID, true})
}

// Publish links a completed temporary file into dir without replacing existing files.
func Publish(temp, dir, filename string) (string, error) {
	if !SafeName(filename) {
		return "", errors.New("invalid filename")
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 0; ; i++ {
		name := filename
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		path := filepath.Join(dir, name)
		// A hard link publishes the verified file atomically without replacing another download.
		if e := os.Link(temp, path); errors.Is(e, os.ErrExist) {
			continue
		} else if e != nil {
			return "", e
		}
		return path, nil
	}
}
