package transport

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/pairing"
	"github.com/soham/lanbridge/internal/protocol"
)

func TestHeartbeatWatchdog(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s := &Session{high: make(chan request), pongs: make(chan uint64, 1)}
	done := make(chan error, 1)
	go func() { done <- s.ping(ctx, 25*time.Millisecond) }()
	for i := 0; i < 2; i++ {
		select {
		case req := <-s.high:
			req.result <- nil
			if i == 0 {
				s.pongs <- binary.BigEndian.Uint64(req.frame.Payload)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if err := <-done; err == nil || ctx.Err() != nil {
		t.Fatal("watchdog did not close unresponsive session", err)
	}
}

func sockets(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a, err := net.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.Accept()
	if err != nil {
		a.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}
func TestPairAndMultiplex(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ad, bd := t.TempDir(), t.TempDir()
	a, err := identity.Load(ad)
	if err != nil {
		t.Fatal(err)
	}
	b, err := identity.Load(bd)
	if err != nil {
		t.Fatal(err)
	}
	again, err := identity.Load(ad)
	if err != nil || again.ID != a.ID {
		t.Fatal("identity changed", err)
	}
	verifyTLS := func(expected string, want bool) {
		t.Helper()
		x, y := sockets(t)
		client := tls.Client(x, a.TrustedTLS(ad, expected))
		server := tls.Server(y, b.TrustedTLS(bd, ""))
		done := make(chan error, 1)
		go func() { done <- server.HandshakeContext(ctx); y.Close() }()
		clientErr := client.HandshakeContext(ctx)
		x.Close()
		serverErr := <-done
		if (clientErr == nil && serverErr == nil) != want {
			t.Fatalf("TLS: client=%v server=%v", clientErr, serverErr)
		}
	}
	verifyTLS(b.ID, false)
	pair := func(accept bool) {
		t.Helper()
		x, y := sockets(t)
		codes := make(chan string, 2)
		confirm := func(yes bool) func(context.Context, config.TrustedPeer, string) bool {
			return func(_ context.Context, _ config.TrustedPeer, code string) bool { codes <- code; return yes }
		}
		done := make(chan error, 1)
		go func() {
			_, err := pairing.Pair(ctx, tls.Server(y, b.PairTLS()), false, b, bd, "B", confirm(accept))
			done <- err
		}()
		_, err := pairing.Pair(ctx, tls.Client(x, a.PairTLS()), true, a, ad, "A", confirm(true))
		other := <-done
		if (err == nil) != accept || (other == nil) != accept {
			t.Fatalf("pair: %v / %v", err, other)
		}
		left, right := <-codes, <-codes
		if left != right || len(left) != 6 {
			t.Fatalf("codes %q / %q", left, right)
		}
	}
	pair(false)
	for _, dir := range []string{ad, bd} {
		p, err := config.LoadPeers(dir)
		if err != nil || len(p) != 0 {
			t.Fatal("decline persisted trust", p, err)
		}
	}
	pair(true)
	verifyTLS("wrong-target", false)
	verifyTLS(b.ID, true)
	x, y := sockets(t)
	ar, br := make(chan *Session, 1), make(chan *Session, 1)
	am, bm := Manager{Identity: a, Dir: ad, Ready: ar}, Manager{Identity: b, Dir: bd, Ready: br}
	ended := make(chan error, 2)
	go func() { ended <- bm.serveConn(ctx, y) }()
	go func() { ended <- am.run(ctx, tls.Client(x, a.TrustedTLS(ad, b.ID)), true) }()
	var sender, receiver *Session
	select {
	case sender = <-ar:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case receiver = <-br:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if sender.PeerID != b.ID || receiver.PeerID != a.ID {
		t.Fatal("session identity mismatch")
	}
	var wg sync.WaitGroup
	for _, id := range []uint32{1, 3, 5} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 8; n++ {
				if err := sender.Send(ctx, protocol.Frame{Type: protocol.MsgFileChunk, StreamID: id, Payload: []byte(fmt.Sprint(n))}); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := sender.Send(ctx, protocol.Frame{Type: protocol.MsgClipText, Payload: []byte("clip")}); err != nil {
			t.Error(err)
		}
	}()
	counts := map[uint32]int{}
	for i := 0; i < 25; i++ {
		select {
		case f, ok := <-receiver.Incoming():
			if !ok {
				t.Fatal("early disconnect")
			}
			if f.StreamID == 0 {
				if string(f.Payload) != "clip" {
					t.Fatal(f)
				}
			} else if string(f.Payload) != fmt.Sprint(counts[f.StreamID]) {
				t.Fatal("out of order", f)
			}
			counts[f.StreamID]++
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	wg.Wait()
	if counts[0] != 1 || counts[1] != 8 || counts[3] != 8 || counts[5] != 8 {
		t.Fatal(counts)
	}
	cancel()
	<-ended
	<-ended
}
