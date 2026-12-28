package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	qrcode "github.com/skip2/go-qrcode"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/discovery"
	"github.com/soham/lanbridge/internal/history"
	"github.com/soham/lanbridge/internal/ipc"
	"github.com/soham/lanbridge/internal/pairing"
	"github.com/soham/lanbridge/internal/transfer"
	"github.com/soham/lanbridge/internal/transport"
	"github.com/soham/lanbridge/internal/web"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Bridge struct {
	Dir                string
	Config             config.Config
	Watcher            *clipboard.Watcher
	Approve            func(context.Context, transfer.Offer) bool
	ConfirmMobileFiles bool
	History            history.Ring
	Tokens             pairing.Tokens
	registry           discovery.PeerRegistry
	mu                 sync.Mutex
	peers              map[string]*peer
	mobile             *web.Server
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
	case "dashboard":
		state := struct {
			Name, Downloads          string
			ConnectedInvitations     []string
			Clipboard, Paused, Phone bool
			Desktops                 int
			Events                   []history.Event
			Transfers                []web.Progress
		}{
			Name: b.Config.DeviceName, Downloads: b.Config.DownloadDir, Clipboard: b.Watcher != nil,
			Paused: b.Watcher != nil && b.Watcher.Paused(), Phone: b.mobile.Online(), Desktops: len(b.connected()), Events: b.History.Recent(),
			Transfers:            b.mobile.Transfers(),
			ConnectedInvitations: b.mobile.ConnectedInvitations(),
		}
		data, e := json.Marshal(state)
		return string(data), e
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
	case "qr", "invitation":
		ip, e := invitationAddress()
		if e != nil {
			return "", e
		}
		t, e := b.Tokens.Issue()
		if e != nil {
			return "", e
		}
		link := fmt.Sprintf("https://%s:%d/pair?t=%s#%s", ip, b.Config.WebPort, t, b.mobile.Fingerprint())
		if r.Command == "qr" {
			return link, nil
		}
		png, e := qrcode.Encode(link, qrcode.Medium, 256)
		if e != nil {
			return "", e
		}
		data, e := json.Marshal(struct {
			URL string
			PNG []byte
			ID  string
		}{link, png, web.InvitationID(t)})
		return string(data), e
	case "send":
		peers := b.connected()
		if len(peers) == 0 && !b.mobile.Online() {
			return "", errors.New("no connected desktops or browsers")
		}
		for _, path := range r.Args {
			if e := b.sendPath(ctx, peers, path); e != nil {
				return "", e
			}
		}
		return "Shared with connected devices", nil
	}
	return "", errors.New("unknown command")
}

// Prefer a configured private LAN over an autoconfiguration address on another adapter.
func invitationAddress() (netip.Addr, error) {
	interfaces, e := net.Interfaces()
	if e != nil {
		return netip.Addr{}, e
	}
	var fallback netip.Addr
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, e := iface.Addrs()
		if e != nil {
			continue
		}
		for _, a := range addrs {
			p, e := netip.ParsePrefix(a.String())
			if e != nil || !p.Addr().Is4() {
				continue
			}
			if p.Addr().IsPrivate() {
				return p.Addr(), nil
			}
			if p.Addr().IsLinkLocalUnicast() {
				fallback = p.Addr()
			}
		}
	}
	if fallback.IsValid() {
		return fallback, nil
	}
	return netip.Addr{}, errors.New("no LAN address")
}
func (b *Bridge) sendPath(ctx context.Context, peers []*peer, path string) error {
	file, cleanup, e := transfer.Prepare(ctx, path)
	if e != nil {
		return e
	}
	defer cleanup()
	if b.mobile.Online() {
		shared := file
		if file != path {
			// Keep an archive available after Prepare's temporary directory is removed.
			if e = os.MkdirAll(b.Config.DownloadDir, 0700); e != nil {
				return e
			}
			in, e := os.Open(file)
			if e != nil {
				return e
			}
			defer in.Close()
			tmp, e := os.CreateTemp(b.Config.DownloadDir, ".lanbridge-share-*")
			if e != nil {
				return e
			}
			defer os.Remove(tmp.Name())
			_, e = io.Copy(tmp, in)
			ce := tmp.Close()
			if e != nil {
				return e
			}
			if ce != nil {
				return ce
			}
			shared, e = transfer.Publish(tmp.Name(), b.Config.DownloadDir, filepath.Base(file))
			if e != nil {
				return e
			}
		}
		if e = b.mobile.File(shared); e != nil {
			return e
		}
	}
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
	b.mobile, e = web.New(web.Settings{Name: b.Config.DeviceName, Dir: b.Config.DownloadDir, AllowPublic: b.Config.AllowNonPrivateSubnets, AutoAccept: int64(b.Config.AutoAcceptMaxMB) << 20, ConfirmFiles: b.ConfirmMobileFiles, Tokens: &b.Tokens, Approve: b.Approve,
		Apply: func(ctx context.Context, text string) error {
			if b.Watcher == nil {
				return errors.New("clipboard unavailable")
			}
			item := clipboard.Item{Format: clipboard.Text, Data: []byte(text)}
			if e := b.Watcher.Apply(ctx, item); e != nil {
				return e
			}
			b.History.Add(history.Event{Kind: "clipboard received", Peer: "browser", Bytes: int64(len(item.Data))})
			b.broadcast(ctx, item)
			return nil
		}, Received: func(name string, n int64) {
			b.History.Add(history.Event{Kind: "file received", Peer: "browser", Name: name, Bytes: n})
		}})
	if e != nil {
		return e
	}
	l, e := net.Listen("tcp4", fmt.Sprintf(":%d", b.Config.TCPPort))
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(ctx)
	wl, e := net.Listen("tcp4", fmt.Sprintf(":%d", b.Config.WebPort))
	if e != nil {
		l.Close()
		cancel()
		return e
	}
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	ready := make(chan *transport.Session)
	m := &transport.Manager{Identity: id, Dir: b.Dir, AllowPublic: b.Config.AllowNonPrivateSubnets, Ready: ready}
	b.peers = make(map[string]*peer)
	errs := make(chan error, 5)
	start := func(fn func() error) { wg.Add(1); go func() { defer wg.Done(); errs <- fn() }() }
	start(func() error { return m.Serve(ctx, l) })
	start(func() error { return b.mobile.Serve(ctx, wl) })
	start(func() error {
		return b.registry.Run(ctx, discovery.Announcement{ID: id.ID[:16], Name: b.Config.DeviceName, TCPPort: b.Config.TCPPort, WebPort: b.Config.WebPort}, b.Config.AllowNonPrivateSubnets)
	})
	start(func() error { return ipc.Serve(ctx, b.Dir, b.control) })
	if b.Watcher != nil {
		b.Watcher.Pause(!b.Config.ClipboardSyncEnabled)
		start(func() error {
			return b.Watcher.Run(ctx, func(ctx context.Context, i clipboard.Item) error {
				b.broadcast(ctx, i)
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
func (b *Bridge) broadcast(ctx context.Context, i clipboard.Item) {
	b.mobile.Clipboard(i)
	for _, p := range b.connected() {
		p.clipMu.Lock()
		e := clipboard.Send(ctx, i, p.s.Send)
		p.clipMu.Unlock()
		if e == nil {
			b.History.Add(history.Event{Kind: "clipboard sent", Peer: p.s.PeerID, Bytes: int64(len(i.Data))})
		}
	}
}
