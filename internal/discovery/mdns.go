package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

const service = "_lanbridge._tcp"

var validID = regexp.MustCompile("^[A-Za-z2-7]{16}$")
var unsafeLabel = regexp.MustCompile("[^a-z0-9-]+")

// AllowedAddr checks an advertised address before it can become a dial target.
func AllowedAddr(ip netip.Addr, allowPublic bool) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || (allowPublic && ip.IsGlobalUnicast())
}

type Announcement struct {
	ID, Name         string
	TCPPort, WebPort uint16
}

type Peer struct {
	Announcement
	OS        string
	Addresses []netip.Addr
}

type PeerRegistry struct {
	mu    sync.RWMutex
	peers map[string]Peer
}

func (r *PeerRegistry) Snapshot() []Peer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Peer, 0, len(r.peers))
	for _, p := range r.peers {
		p.Addresses = slices.Clone(p.Addresses)
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (r *PeerRegistry) observe(e *zeroconf.ServiceEntry, allowPublic bool) {
	txt := make(map[string]string)
	for _, s := range e.Text {
		k, v, ok := strings.Cut(s, "=")
		if ok {
			txt[k] = v
		}
	}
	web, err := strconv.ParseUint(txt["web"], 10, 16)
	if err != nil || web == 0 || e.Port < 1 || e.Port > 65535 || txt["v"] != "1" || !validID.MatchString(txt["id"]) || txt["name"] == "" || (txt["os"] != "windows" && txt["os"] != "linux") {
		return
	}
	p := Peer{Announcement: Announcement{ID: strings.ToUpper(txt["id"]), Name: txt["name"], TCPPort: uint16(e.Port), WebPort: uint16(web)}, OS: txt["os"]}
	for _, raw := range e.AddrIPv4 {
		ip, ok := netip.AddrFromSlice(raw)
		if ok && ip.Unmap().Is4() && AllowedAddr(ip, allowPublic) && !slices.Contains(p.Addresses, ip.Unmap()) {
			p.Addresses = append(p.Addresses, ip.Unmap())
		}
	}
	if len(p.Addresses) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.peers == nil {
		r.peers = make(map[string]Peer)
	}
	r.peers[p.ID] = p
}

func interfaces(allowPublic bool) ([]net.Interface, []string, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	var ifaces []net.Interface
	var keys []string
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			return nil, nil, err
		}
		found := false
		for _, a := range addrs {
			prefix, err := netip.ParsePrefix(a.String())
			if err == nil && prefix.Addr().Is4() && AllowedAddr(prefix.Addr(), allowPublic) {
				keys = append(keys, fmt.Sprintf("%d:%s", i.Index, prefix))
				found = true
			}
		}
		if found {
			ifaces = append(ifaces, i)
		}
	}
	sort.Strings(keys)
	return ifaces, keys, nil
}

// Run advertises and browses until cancellation, rebinding when LAN addresses change.
func (r *PeerRegistry) Run(ctx context.Context, a Announcement, allowPublic bool) error {
	if !validID.MatchString(a.ID) || strings.TrimSpace(a.Name) == "" || len(a.Name) > 250 || a.TCPPort == 0 || a.WebPort == 0 {
		return errors.New("invalid discovery announcement")
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		ifaces, keys, err := interfaces(allowPublic)
		if err != nil {
			return err
		}
		if len(ifaces) > 0 {
			if err := r.session(ctx, a, allowPublic, ifaces, keys, ticker.C); err != nil {
				return err
			}
			r.mu.Lock()
			r.peers = nil
			r.mu.Unlock()
			continue
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

func (r *PeerRegistry) session(ctx context.Context, a Announcement, allowPublic bool, ifaces []net.Interface, keys []string, ticks <-chan time.Time) error {
	label := unsafeLabel.ReplaceAllString(strings.ToLower(a.Name), "-")
	label = strings.Trim(label[:min(len(label), 45)], "-")
	if label == "" {
		label = "lanbridge"
	}
	txt := []string{"v=1", "id=" + a.ID, "name=" + a.Name, "os=" + runtime.GOOS, fmt.Sprintf("web=%d", a.WebPort), fmt.Sprintf("port=%d", a.TCPPort)}
	server, err := zeroconf.Register(label+"-"+a.ID[:8], service, "local.", int(a.TCPPort), txt, ifaces)
	if err != nil {
		return err
	}
	defer server.Shutdown()
	resolver, err := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4), zeroconf.SelectIfaces(ifaces))
	if err != nil {
		return err
	}
	sub, cancel := context.WithCancel(ctx)
	entries := make(chan *zeroconf.ServiceEntry)
	err = resolver.Browse(sub, service, "local.", entries)
	defer func() {
		cancel()
		for range entries {
		}
	}()
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-entries:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return errors.New("mDNS browser closed")
			}
			r.observe(e, allowPublic)
		case <-ticks:
			_, current, err := interfaces(allowPublic)
			if err != nil {
				return err
			}
			if !slices.Equal(keys, current) {
				return nil
			}
		}
	}
}
