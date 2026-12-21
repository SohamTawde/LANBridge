package transport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/transfer"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestLargeLoopbackTransfer(t *testing.T) {
	if testing.Short() {
		t.Skip("100 MiB transfer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ad, bd := t.TempDir(), t.TempDir()
	a, e := identity.Load(ad)
	if e != nil {
		t.Fatal(e)
	}
	b, e := identity.Load(bd)
	if e != nil {
		t.Fatal(e)
	}
	for dir, other := range map[string]*identity.Identity{ad: b, bd: a} {
		if e = config.SavePeers(dir, []config.TrustedPeer{{DeviceID: other.ID, PublicKey: other.PublicKey(), PairedAt: time.Now()}}); e != nil {
			t.Fatal(e)
		}
	}
	path := filepath.Join(ad, "random.bin")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	hash := sha256.New()
	const size = 100 << 20
	_, e = io.CopyN(io.MultiWriter(f, hash), rand.Reader, size)
	ce := f.Close()
	if e != nil || ce != nil {
		t.Fatal(e, ce)
	}
	x, y := sockets(t)
	ar, br := make(chan *Session, 1), make(chan *Session, 1)
	am, bm := Manager{Identity: a, Dir: ad, Ready: ar}, Manager{Identity: b, Dir: bd, Ready: br}
	done := make(chan error, 2)
	go func() { done <- bm.serveConn(ctx, y) }()
	go func() { done <- am.run(ctx, tls.Client(x, a.TrustedTLS(ad, b.ID)), true) }()
	ready := func(ch <-chan *Session) *Session {
		t.Helper()
		select {
		case s := <-ch:
			return s
		case e := <-done:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return nil
	}
	src, dst := ready(ar), ready(br)
	defer func() { cancel(); <-done; <-done }()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak atomic.Uint64
	stop := make(chan struct{})
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()
	defer func() {
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		allocated := after.TotalAlloc - before.TotalAlloc
		t.Logf("allocated %.1f MiB during transfer", float64(allocated)/(1<<20))
		// Catch a full-file copy even when frequent GC hides it from the sampler.
		if allocated >= size/2 {
			t.Errorf("allocated at least half the file size during streaming")
		}
		close(stop)
		<-sampled
		t.Logf("sampled peak Go heap %.1f MiB", float64(peak.Load())/(1<<20))
		if peak.Load() >= 25<<20 {
			t.Errorf("heap exceeded 25 MiB")
		}
	}()
	received := make(chan error, 1)
	go func() {
		p, e := transfer.ReceiveFile(ctx, transfer.Stream{ID: 1, In: dst.Incoming(), Send: dst.Send}, bd, 50<<20, func(_ context.Context, o transfer.Offer) bool { return o.Size == size })
		if e == nil {
			var f *os.File
			f, e = os.Open(p)
			if e == nil {
				defer f.Close()
				h := sha256.New()
				_, e = io.Copy(h, f)
				if !bytes.Equal(h.Sum(nil), hash.Sum(nil)) {
					t.Error("destination differs from source")
				}
			}
		}
		received <- e
	}()
	if e := transfer.SendFile(ctx, transfer.Stream{ID: 1, In: src.Incoming(), Send: src.Send}, path); e != nil {
		t.Fatal(e)
	}
	if e := <-received; e != nil {
		t.Fatal(e)
	}
}
