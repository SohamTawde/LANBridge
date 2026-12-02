package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	qrcode "github.com/skip2/go-qrcode"
	"github.com/soham/lanbridge/internal/bridge"
	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/discovery"
	"github.com/soham/lanbridge/internal/ipc"
	"github.com/soham/lanbridge/internal/pairing"
	"github.com/soham/lanbridge/internal/transfer"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"
)

const usage = "lanbridge daemon | pair listen | pair <LAN-IP> | send <files> | qr | peers | history | clip pause|resume"

func console(ctx context.Context) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(os.Stdin)
		for s.Scan() {
			select {
			case lines <- strings.TrimSpace(s.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	return lines
}
func pair(ctx context.Context, dir string, c config.Config, arg string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	id, e := identity.Load(dir)
	if e != nil {
		return e
	}
	var conn net.Conn
	first := arg != "listen"
	if first {
		ip, e := netip.ParseAddr(arg)
		if e != nil || !discovery.AllowedAddr(ip, c.AllowNonPrivateSubnets) {
			return errors.New("expected a LAN IP address")
		}
		conn, e = (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "47892"))
		if e != nil {
			return e
		}
	} else {
		l, e := net.Listen("tcp4", ":47892")
		if e != nil {
			return e
		}
		defer l.Close()
		stop := context.AfterFunc(ctx, func() { l.Close() })
		defer stop()
		fmt.Println("Waiting for pairing on TCP port 47892")
		conn, e = l.Accept()
		if e != nil {
			return e
		}
		src := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()
		if !discovery.AllowedAddr(src, c.AllowNonPrivateSubnets) {
			conn.Close()
			return errors.New("non-LAN pairing request")
		}
	}
	var tc *tls.Conn
	if first {
		tc = tls.Client(conn, id.PairTLS())
	} else {
		tc = tls.Server(conn, id.PairTLS())
	}
	lines := console(ctx)
	p, e := pairing.Pair(ctx, tc, first, id, dir, c.DeviceName, func(ctx context.Context, p config.TrustedPeer, code string) bool {
		fmt.Printf("Pair with %q. Compare both screens, then enter %s to confirm: ", p.DisplayName, code)
		select {
		case line := <-lines:
			return line == code
		case <-ctx.Done():
			return false
		}
	})
	if e == nil {
		fmt.Printf("Paired with %q\n", p.DisplayName)
	}
	return e
}
func run() error {
	if len(os.Args) < 2 {
		return errors.New(usage)
	}
	dir, e := config.Dir()
	if e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch os.Args[1] {
	case "daemon", "pair":
		cfg, e := config.Load(dir)
		if e != nil {
			return e
		}
		if os.Args[1] == "pair" {
			if len(os.Args) != 3 {
				return errors.New(usage)
			}
			return pair(ctx, dir, cfg, os.Args[2])
		}
		backend, e := clipboard.Open()
		if e != nil && cfg.ClipboardSyncEnabled {
			return e
		}
		b := bridge.Bridge{Dir: dir, Config: cfg}
		if e == nil {
			b.Watcher = &clipboard.Watcher{Backend: backend, Images: cfg.SyncImages, MaxImageBytes: int64(cfg.MaxClipboardImageMB) << 20}
		}
		var prompt sync.Mutex
		lines := console(ctx)
		b.Approve = func(ctx context.Context, o transfer.Offer) bool {
			prompt.Lock()
			defer prompt.Unlock()
			fmt.Printf("Receive %q (%d bytes)? Enter %s to accept: ", o.Name, o.Size, o.ID)
			select {
			case ans := <-lines:
				return ans == o.ID
			case <-ctx.Done():
				return false
			case <-time.After(2 * time.Minute):
				return false
			}
		}
		return b.Run(ctx)
	default:
		s, e := ipc.Call(ctx, dir, ipc.Request{Command: os.Args[1], Args: os.Args[2:]})
		if e != nil {
			return e
		}
		if os.Args[1] == "qr" {
			code, e := qrcode.New(s, qrcode.Medium)
			if e != nil {
				return e
			}
			fmt.Print(code.ToSmallString(false))
		}
		fmt.Println(s)
		return nil
	}
}
func main() {
	if e := run(); e != nil && !errors.Is(e, context.Canceled) {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
