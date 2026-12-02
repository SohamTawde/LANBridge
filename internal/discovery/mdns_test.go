package discovery

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/grandcat/zeroconf"
)

func TestAddressPolicy(t *testing.T) {
	for s, want := range map[string]bool{"10.1.2.3": true, "169.254.1.2": true, "172.31.1.1": true, "172.32.0.1": false, "::ffff:192.168.1.2": true, "fe80::1": true, "127.0.0.1": false, "::": false, "::1": false, "224.0.0.251": false, "8.8.8.8": false} {
		if AllowedAddr(netip.MustParseAddr(s), false) != want {
			t.Error(s)
		}
	}
	if !AllowedAddr(netip.MustParseAddr("8.8.8.8"), true) || AllowedAddr(netip.MustParseAddr("127.0.0.1"), true) {
		t.Error("public subnet override")
	}
}
func TestRegistry(t *testing.T) {
	var r PeerRegistry
	e := &zeroconf.ServiceEntry{Text: []string{"v=1", "os=windows", "id=ABCDEFGHIJKLMNOP", "name=desk", "web=47891"}, Port: 47890, AddrIPv4: []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("192.168.1.3")}}
	r.observe(e, false)
	r.observe(e, false)
	got := r.Snapshot()
	if len(got) != 1 || len(got[0].Addresses) != 1 || got[0].Addresses[0].String() != "192.168.1.3" {
		t.Fatal(got)
	}
	got[0].Addresses[0] = netip.Addr{}
	if !r.Snapshot()[0].Addresses[0].IsValid() {
		t.Fatal("snapshot aliases registry")
	}
}
func TestMulticastDiscovery(t *testing.T) {
	if os.Getenv("LANBRIDGE_TEST_MDNS") != "1" {
		t.Skip("set LANBRIDGE_TEST_MDNS=1 on a multicast-capable LAN")
	}
	var nonce [10]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id := base32.StdEncoding.EncodeToString(nonce[:])
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var r PeerRegistry
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, Announcement{id, "lanbridge-test", 47890, 47891}, false) }()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatal("discovery ended before observation", err)
		case <-tick.C:
			for _, p := range r.Snapshot() {
				if p.ID == id {
					cancel()
					if err := <-done; !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
					return
				}
			}
		}
	}
}
