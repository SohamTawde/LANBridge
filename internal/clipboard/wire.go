package clipboard

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/soham/lanbridge/internal/protocol"
	"time"
)

type textMessage struct {
	ID        string `json:"msg_id"`
	Timestamp int64  `json:"timestamp_ms"`
	Hash      string `json:"sha256"`
	Text      string `json:"text"`
}

func Send(ctx context.Context, i Item, send func(context.Context, protocol.Frame) error) error {
	if !i.valid() {
		return errors.New("invalid clipboard data")
	}
	hash := sha256.Sum256(i.Data)
	ms := time.Now().UnixMilli()
	var data []byte
	kind := protocol.MsgClipText
	if i.Format == Text {
		var id [16]byte
		if _, e := rand.Read(id[:]); e != nil {
			return e
		}
		var e error
		data, e = json.Marshal(textMessage{hex.EncodeToString(id[:]), ms, hex.EncodeToString(hash[:]), string(i.Data)})
		if e != nil {
			return e
		}
	} else {
		kind = protocol.MsgClipImage
		data = make([]byte, 64, 64+len(i.Data))
		binary.BigEndian.PutUint64(data, uint64(ms))
		copy(data[8:40], hash[:])
		binary.BigEndian.PutUint64(data[40:], uint64(len(i.Data)))
		data = append(data, i.Data...)
	}
	for len(data) > 0 {
		n := min(len(data), protocol.MaxPayload)
		f := protocol.Frame{Type: kind, Payload: data[:n]}
		if n < len(data) {
			f.Flags = protocol.FlagMore
		}
		if e := send(ctx, f); e != nil {
			return e
		}
		data = data[n:]
	}
	return nil
}

// Decoder belongs to one peer. Serialize sends of clipboard items per peer.
type Decoder struct {
	kind protocol.MessageType
	data []byte
}

func (d *Decoder) Push(f protocol.Frame) (*Item, error) {
	if f.Type != protocol.MsgClipText && f.Type != protocol.MsgClipImage || f.Flags & ^byte(protocol.FlagMore) != 0 || len(f.Payload) == 0 || len(f.Payload) > protocol.MaxPayload || len(d.data) > 0 && d.kind != f.Type {
		return nil, errors.New("invalid clipboard frame")
	}
	limit := 6*(1<<20) + 512
	if f.Type == protocol.MsgClipImage {
		limit = 10<<20 + 64
	}
	if len(f.Payload) > limit-len(d.data) {
		return nil, errors.New("clipboard limit exceeded")
	}
	d.kind = f.Type
	d.data = append(d.data, f.Payload...)
	if f.Flags == protocol.FlagMore {
		return nil, nil
	}
	b := d.data
	d.data = nil
	var i Item
	var digest []byte
	if f.Type == protocol.MsgClipImage {
		if len(b) < 64 || binary.BigEndian.Uint64(b[40:]) != uint64(len(b)-64) {
			return nil, errors.New("invalid image length")
		}
		i = Item{PNG, b[64:]}
		digest = b[8:40]
	} else {
		var v textMessage
		if e := json.Unmarshal(b, &v); e != nil {
			return nil, e
		}
		i = Item{Text, []byte(v.Text)}
		digest, _ = hex.DecodeString(v.Hash)
	}
	h := sha256.Sum256(i.Data)
	if !bytes.Equal(h[:], digest) || !i.valid() {
		return nil, errors.New("invalid clipboard payload")
	}
	return &i, nil
}
