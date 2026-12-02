// Package ipc provides the local command channel between the CLI and a daemon.
package ipc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Request struct {
	Command string
	Args    []string
}
type Handler func(context.Context, Request) (string, error)
type endpoint struct{ Network, Address, Token string }

func (r Request) valid() bool {
	switch r.Command {
	case "peers", "qr", "history", "dashboard", "invitation":
		return len(r.Args) == 0
	case "clip":
		return len(r.Args) == 1 && (r.Args[0] == "pause" || r.Args[0] == "resume")
	case "send":
		return len(r.Args) > 0
	}
	return false
}
func Serve(ctx context.Context, dir string, handle Handler) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	var key [32]byte
	guard, err := os.OpenFile(filepath.Join(dir, "control.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer guard.Close()
	if err = lock(guard); err != nil {
		return fmt.Errorf("control endpoint already in use: %w", err)
	}
	if _, e := rand.Read(key[:]); e != nil {
		return e
	}
	ep := endpoint{"unix", filepath.Join(dir, "control.sock"), hex.EncodeToString(key[:])}
	if runtime.GOOS == "windows" {
		ep.Network, ep.Address = "tcp4", "127.0.0.1:0"
	} else if st, e := os.Lstat(ep.Address); e == nil && st.Mode()&os.ModeSocket != 0 {
		if err = os.Remove(ep.Address); err != nil {
			return err
		}
	}
	l, err := net.Listen(ep.Network, ep.Address)
	if err != nil {
		return err
	}
	defer l.Close()
	ep.Address = l.Addr().String()
	f, err := os.CreateTemp(dir, ".control-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(ep)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	path := filepath.Join(dir, "control.json")
	if err = os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("publish control endpoint: %w", err)
	}
	defer os.Remove(path)
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/control" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+ep.Token)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		var req Request
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); e != nil || !req.valid() {
			http.Error(w, "invalid command", 400)
			return
		}
		result, e := handle(r.Context(), req)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		fmt.Fprint(w, result)
	})}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	err = srv.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return ctx.Err()
	}
	return err
}
func Call(ctx context.Context, dir string, r Request) (string, error) {
	if !r.valid() {
		return "", errors.New("expected send <paths>, peers, qr, history or clip pause|resume")
	}
	b, e := os.ReadFile(filepath.Join(dir, "control.json"))
	if e != nil {
		return "", e
	}
	var ep endpoint
	if e = json.Unmarshal(b, &ep); e != nil {
		return "", e
	}
	if ep.Network == "tcp4" {
		host, _, err := net.SplitHostPort(ep.Address)
		if err != nil || host != "127.0.0.1" {
			return "", errors.New("invalid local endpoint")
		}
	} else if ep.Network != "unix" || ep.Address != filepath.Join(dir, "control.sock") {
		return "", errors.New("invalid control socket")
	}
	if r.Command == "send" {
		args := make([]string, len(r.Args))
		for i, p := range r.Args {
			args[i], e = filepath.Abs(p)
			if e != nil {
				return "", e
			}
		}
		r.Args = args
	}
	b, e = json.Marshal(r)
	if e != nil {
		return "", e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "http://localhost/control", strings.NewReader(string(b)))
	if e != nil {
		return "", e
	}
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, ep.Network, ep.Address)
	}}
	defer tr.CloseIdleConnections()
	resp, e := tr.RoundTrip(req)
	if e != nil {
		return "", e
	}
	defer resp.Body.Close()
	b, e = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if e != nil {
		return "", e
	}
	if resp.StatusCode != 200 {
		return "", errors.New(strings.TrimSpace(string(b)))
	}
	return string(b), nil
}
