// Package bridge connects trusted transport sessions to desktop services.
package bridge

import (
	"context"
	"errors"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/history"
	"github.com/soham/lanbridge/internal/protocol"
	"github.com/soham/lanbridge/internal/transfer"
	"github.com/soham/lanbridge/internal/transport"
	"path/filepath"
	"sync"
	"time"
)

type stream struct {
	in   chan protocol.Frame
	done chan struct{}
}
type peer struct {
	s       *transport.Session
	mu      sync.Mutex
	clipMu  sync.Mutex
	next    uint32
	streams map[uint32]*stream
}

func (p *peer) open(id uint32) (uint32, *stream, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.streams) >= 16 {
		return 0, nil, errors.New("too many active transfers")
	}
	if id == 0 {
		id = p.next
		p.next += 2
		if p.next == 0 {
			p.next = 2
		}
	}
	if p.streams[id] != nil {
		return 0, nil, errors.New("duplicate transfer")
	}
	q := &stream{make(chan protocol.Frame, 1), make(chan struct{})}
	p.streams[id] = q
	return id, q, nil
}
func (p *peer) release(id uint32, q *stream) {
	p.mu.Lock()
	delete(p.streams, id)
	close(q.done)
	p.mu.Unlock()
}
func (p *peer) sendFile(ctx context.Context, path string) error {
	id, q, e := p.open(0)
	if e != nil {
		return e
	}
	defer p.release(id, q)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-p.s.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	e = transfer.SendFile(ctx, transfer.Stream{ID: id, In: q.in, Send: p.s.Send}, path)
	if e != nil {
		p.abort(id)
	}
	return e
}
func (p *peer) abort(id uint32) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	p.s.Send(ctx, protocol.Frame{Type: protocol.MsgError, StreamID: id, Payload: []byte(`{"code":"transfer_closed"}`)})
}
func (b *Bridge) attach(ctx context.Context, s *transport.Session) {
	ctx, cancel := context.WithCancel(ctx)
	p := &peer{s: s, next: 2, streams: make(map[uint32]*stream)}
	if s.Outbound {
		p.next = 1
	}
	b.mu.Lock()
	b.peers[s.PeerID] = p
	b.mu.Unlock()
	var workers sync.WaitGroup
	defer func() {
		cancel()
		workers.Wait()
		b.mu.Lock()
		if b.peers[s.PeerID] == p {
			delete(b.peers, s.PeerID)
		}
		b.mu.Unlock()
	}()
	var decoder clipboard.Decoder
	for {
		select {
		case <-ctx.Done():
			return
		case f, ok := <-s.Incoming():
			if !ok {
				return
			}
			switch f.Type {
			case protocol.MsgClipText, protocol.MsgClipImage:
				item, e := decoder.Push(f)
				if e != nil {
					decoder = clipboard.Decoder{}
					continue
				}
				if item != nil && b.Watcher != nil && b.Watcher.Apply(ctx, *item) == nil {
					b.mobile.Clipboard(*item)
					b.History.Add(history.Event{Kind: "clipboard received", Peer: s.PeerID, Bytes: int64(len(item.Data))})
				}
			case protocol.MsgFileOffer:
				if (f.StreamID%2 == 1) == s.Outbound {
					p.abort(f.StreamID)
					continue
				}
				id, q, e := p.open(f.StreamID)
				if e != nil {
					p.abort(f.StreamID)
					continue
				}
				q.in <- f
				workers.Add(1)
				go func() {
					defer workers.Done()
					defer p.release(id, q)
					path, e := transfer.ReceiveFile(ctx, transfer.Stream{ID: id, In: q.in, Send: s.Send}, b.Config.DownloadDir, int64(b.Config.AutoAcceptMaxMB)<<20, b.Approve)
					if e != nil {
						p.abort(id)
						return
					}
					b.History.Add(history.Event{Kind: "file received", Peer: s.PeerID, Name: filepath.Base(path)})
					b.mobile.File(path)
				}()
			case protocol.MsgFileChunk, protocol.MsgFileComplete, protocol.MsgFileAccept, protocol.MsgError:
				p.mu.Lock()
				q := p.streams[f.StreamID]
				p.mu.Unlock()
				if q != nil {
					select {
					case q.in <- f:
					case <-q.done:
					case <-s.Done():
						return
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}
}
