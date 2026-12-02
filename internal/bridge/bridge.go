package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/discovery"
	"github.com/soham/lanbridge/internal/history"
	"github.com/soham/lanbridge/internal/ipc"
	"github.com/soham/lanbridge/internal/pairing"
	"github.com/soham/lanbridge/internal/transfer"
	"github.com/soham/lanbridge/internal/transport"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Bridge struct {
	Dir      string
	Config   config.Config
	Watcher  *clipboard.Watcher
	Approve  func(context.Context, transfer.Offer) bool
	History  history.Ring
	Tokens   pairing.Tokens
	registry discovery.PeerRegistry
	mu       sync.Mutex
	peers    map[string]*peer
}

func (b *Bridge) connected() []*peer {
	b.mu.Lock()
	defer b.mu.Unlock()
	var peers []*peer
	for _, p := range b.peers {
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].s.PeerID < peers[j].s.PeerID })
	return peers
}
func (b *Bridge) control(ctx context.Context, r ipc.Request) (string, error) {
	switch r.Command {
	case "history":
		data, e := json.MarshalIndent(b.History.Recent(), "", "  ")
		return string(data), e
	case "peers":
		data, e := json.MarshalIndent(b.registry.Snapshot(), "", "  ")
		return string(data), e
	case "clip":
		if b.Watcher == nil {
			return "", errors.New("clipboard unavailable")
		}
		b.Watcher.Pause(r.Args[0] == "pause")
		return r.Args[0], nil
	case "qr":
		addrs, e := net.InterfaceAddrs()
		if e != nil {
			return "", e
		}
		for _, a := range addrs {
			p, e := netip.ParsePrefix(a.String())
			if e == nil && p.Addr().Is4() && discovery.AllowedAddr(p.Addr(), false) {
				t, e := b.Tokens.Issue()
				if e != nil {
					return "", e
				}
				return fmt.Sprintf("http://%s:%d/pair?t=%s", p.Addr(), b.Config.WebPort, t), nil
			}
		}
		return "", errors.New("no LAN address")
	case "send":
		peers := b.connected()
		if len(peers) == 0 {
			return "", errors.New("no connected trusted peers")
		}
		for _, path := range r.Args {
			if e := b.sendPath(ctx, peers, path); e != nil {
				return "", e
			}
		}
		return "Transfer verified", nil
	}
	return "", errors.New("unknown command")
}
func (b *Bridge) sendPath(ctx context.Context, peers []*peer, path string) error {
	file, cleanup, e := transfer.Prepare(ctx, path)
	if e != nil {
		return e
	}
	defer cleanup()
	for _, p := range peers {
		if e = p.sendFile(ctx, file); e != nil {
			return e
		}
		b.History.Add(history.Event{Kind: "file sent", Peer: p.s.PeerID, Name: filepath.Base(file)})
	}
	return nil
}
func (b *Bridge) Run(ctx context.Context) error {
	id, e := identity.Load(b.Dir)
	if e != nil {
		return e
	}
	l, e := net.Listen("tcp4", fmt.Sprintf(":%d", b.Config.TCPPort))
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	ready := make(chan *transport.Session)
	m := &transport.Manager{Identity: id, Dir: b.Dir, AllowPublic: b.Config.AllowNonPrivateSubnets, Ready: ready}
	b.peers = make(map[string]*peer)
	errs := make(chan error, 4)
	start := func(fn func() error) { wg.Add(1); go func() { defer wg.Done(); errs <- fn() }() }
	start(func() error { return m.Serve(ctx, l) })
	start(func() error {
		return b.registry.Run(ctx, discovery.Announcement{ID: id.ID[:16], Name: b.Config.DeviceName, TCPPort: b.Config.TCPPort, WebPort: b.Config.WebPort}, b.Config.AllowNonPrivateSubnets)
	})
	start(func() error { return ipc.Serve(ctx, b.Dir, b.control) })
	if b.Watcher != nil {
		b.Watcher.Pause(!b.Config.ClipboardSyncEnabled)
		start(func() error {
			return b.Watcher.Run(ctx, func(ctx context.Context, i clipboard.Item) error {
				for _, p := range b.connected() {
					if clipboard.Send(ctx, i, p.s.Send) == nil {
						b.History.Add(history.Event{Kind: "clipboard sent", Peer: p.s.PeerID, Bytes: int64(len(i.Data))})
					}
				}
				return ctx.Err()
			})
		})
	}
	type dial struct {
		addr   netip.AddrPort
		cancel context.CancelFunc
	}
	dialing := make(map[string]dial)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-errs:
			return e
		case s := <-ready:
			wg.Add(1)
			go func() { defer wg.Done(); b.attach(ctx, s) }()
		case <-tick.C:
			trusted, e := config.LoadPeers(b.Dir)
			if e != nil {
				return e
			}
			visible := b.registry.Snapshot()
			wanted := make(map[string]netip.AddrPort)
			for _, t := range trusted {
				if t.DeviceID == id.ID {
					continue
				}
				for _, p := range visible {
					if strings.HasPrefix(t.DeviceID, p.ID) && len(p.Addresses) > 0 {
						a := p.Addresses[0]
						if old, ok := dialing[t.DeviceID]; ok && slices.Contains(p.Addresses, old.addr.Addr()) {
							a = old.addr.Addr()
						}
						wanted[t.DeviceID] = netip.AddrPortFrom(a, p.TCPPort)
						break
					}
				}
			}
			for k, d := range dialing {
				if wanted[k] != d.addr {
					d.cancel()
					delete(dialing, k)
				}
			}
			for k, a := range wanted {
				if _, ok := dialing[k]; !ok {
					sub, stop := context.WithCancel(ctx)
					dialing[k] = dial{a, stop}
					wg.Add(1)
					go func() { defer wg.Done(); m.Connect(sub, a, k) }()
				}
			}
		}
	}
}
