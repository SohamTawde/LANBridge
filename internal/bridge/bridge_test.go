package bridge

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/ipc"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type testClipboard struct {
	mu   sync.Mutex
	text []byte
}

func (c *testClipboard) Read(_ context.Context, f clipboard.Format) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return bytes.Clone(c.text), nil
}
func (c *testClipboard) Write(_ context.Context, i clipboard.Item) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = bytes.Clone(i.Data)
	return nil
}
func TestDaemonControlAndTransfer(t *testing.T) {
	if os.Getenv("LANBRIDGE_TEST_MDNS") != "1" {
		t.Skip("requires local multicast")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	nodes := [2]*Bridge{}
	ids := [2]*identity.Identity{}
	clips := [2]*testClipboard{}
	for i := range nodes {
		dir := t.TempDir()
		cfg, e := config.Load(dir)
		if e != nil {
			t.Fatal(e)
		}
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		cfg.TCPPort = l.Addr().(*net.TCPAddr).AddrPort().Port()
		l.Close()
		wl, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		cfg.WebPort = wl.Addr().(*net.TCPAddr).AddrPort().Port()
		wl.Close()
		cfg.DownloadDir = filepath.Join(dir, "downloads")
		ids[i], e = identity.Load(dir)
		if e != nil {
			t.Fatal(e)
		}
		clips[i] = &testClipboard{}
		nodes[i] = &Bridge{Dir: dir, Config: cfg, Watcher: &clipboard.Watcher{Backend: clips[i]}}
	}
	for i, b := range nodes {
		other := ids[1-i]
		if e := config.SavePeers(b.Dir, []config.TrustedPeer{{DeviceID: other.ID, PublicKey: other.PublicKey(), PairedAt: time.Now()}}); e != nil {
			t.Fatal(e)
		}
	}
	done := make(chan error, 2)
	for _, b := range nodes {
		go func() { done <- b.Run(ctx) }()
	}
	defer func() {
		cancel()
		for range nodes {
			if e := <-done; e != nil && !errors.Is(e, context.Canceled) {
				t.Error(e)
			}
		}
	}()
	call := func(i int, cmd string, args ...string) (string, error) {
		return ipc.Call(ctx, nodes[i].Dir, ipc.Request{Command: cmd, Args: args})
	}
	until := func(fn func() bool) {
		t.Helper()
		for !fn() {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	until(func() bool {
		for i, b := range nodes {
			if _, e := call(i, "peers"); e != nil || len(b.connected()) != 1 {
				return false
			}
		}
		return true
	})
	if s, e := call(0, "clip", "pause"); e != nil || s != "pause" {
		t.Fatal(s, e)
	}
	if _, e := call(0, "clip", "resume"); e != nil {
		t.Fatal(e)
	}
	time.Sleep(250 * time.Millisecond)
	if e := clips[0].Write(ctx, clipboard.Item{Format: clipboard.Text, Data: []byte("test-snippet")}); e != nil {
		t.Fatal(e)
	}
	until(func() bool { b, _ := clips[1].Read(ctx, clipboard.Text); return string(b) == "test-snippet" })
	source := filepath.Join(nodes[0].Dir, "folder")
	if e := os.Mkdir(source, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(source, "note"), []byte("from IPC"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := call(0, "send", source); e != nil {
		t.Fatal(e)
	}
	z, e := zip.OpenReader(filepath.Join(nodes[1].Config.DownloadDir, "folder.zip"))
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	f, e := z.Open("note")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	b, e := io.ReadAll(f)
	if e != nil || string(b) != "from IPC" {
		t.Fatal(string(b), e)
	}
	until(func() bool { s, _ := call(1, "history"); return strings.Contains(s, "file received") })
	for i := range nodes {
		s, e := call(i, "history")
		if e != nil || strings.Count(s, "clipboard sent") != 1-i || strings.Count(s, "clipboard received") != i {
			t.Fatal("clipboard echoed", s, e)
		}
	}
	if node := os.Getenv("LANBRIDGE_TEST_BROWSER"); node != "" {
		invite, e := call(1, "qr")
		if e != nil {
			t.Fatal(e)
		}
		cmd := exec.CommandContext(ctx, node, "testdata/companion.cjs")
		cmd.Env = append(os.Environ(), "LANBRIDGE_TEST_INVITE="+invite)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("companion: %v: %s", e, out)
		}
		for _, name := range []string{"one.txt", "two.txt"} {
			b, e := os.ReadFile(filepath.Join(nodes[1].Config.DownloadDir, name))
			if e != nil || string(b) != name {
				t.Fatal(name, e)
			}
		}
		until(func() bool { b, _ := clips[0].Read(ctx, clipboard.Text); return string(b) == "phone to desktop" })
	}
}
