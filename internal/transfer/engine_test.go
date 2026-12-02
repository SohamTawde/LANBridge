package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"github.com/soham/lanbridge/internal/protocol"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestReceiverFailuresAndCollision(t *testing.T) {
	for _, mode := range []string{"traversal", "decline", "crc", "digest", "disconnect", "collision"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			body := []byte("new")
			h := sha256.Sum256(body)
			o := Offer{"0123456789abcdef0123456789abcdef", "file", 3, hex.EncodeToString(h[:])}
			limit := int64(10)
			switch mode {
			case "traversal":
				o.Name = "../file"
			case "decline":
				limit = 0
			case "digest":
				o.Hash = hex.EncodeToString(make([]byte, 32))
			}
			b, _ := json.Marshal(o)
			ch := make(chan protocol.Frame, 2)
			ch <- protocol.Frame{Type: protocol.MsgFileOffer, StreamID: 1, Payload: b}
			chunk := make([]byte, 15)
			copy(chunk[12:], body)
			binary.BigEndian.PutUint32(chunk[8:], crc32.ChecksumIEEE(body))
			if mode == "crc" {
				chunk[12]++
			}
			if mode != "disconnect" {
				ch <- protocol.Frame{Type: protocol.MsgFileChunk, StreamID: 1, Payload: chunk}
			}
			close(ch)
			old := filepath.Join(dir, "file")
			if e := os.WriteFile(old, []byte("old"), 0600); e != nil {
				t.Fatal(e)
			}
			p, e := ReceiveFile(context.Background(), Stream{1, ch, func(context.Context, protocol.Frame) error { return nil }}, dir, limit, nil)
			if mode == "collision" {
				if e != nil || filepath.Base(p) != "file (1)" {
					t.Fatal(p, e)
				}
			} else if e == nil {
				t.Fatal("unexpected success")
			}
			if b, _ := os.ReadFile(old); string(b) != "old" {
				t.Fatal("overwrote file")
			}
			parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
			if len(parts) > 0 {
				t.Fatal(parts)
			}
		})
	}
}
