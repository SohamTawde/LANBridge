package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type GoogleResult struct {
	Status int    `json:"status"`
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

// The local backend keeps the PKCE verifier, client configuration and secrets.
// The desktop owns the loopback callback and only opens Google's fixed endpoint.
func (d *Desktop) GoogleSignIn(owner, action, device, password string) GoogleResult {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return GoogleResult{Status: 503}
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	b, err := json.Marshal(map[string]any{"platform": "desktop", "action": action, "device": device, "password": password, "port": port})
	if err != nil {
		return GoogleResult{Status: 400}
	}
	res := d.Account("google-start", "POST", owner, string(b))
	if res.Status != 200 {
		return GoogleResult{Status: res.Status}
	}
	var auth struct{ Ticket, URL string }
	if json.Unmarshal([]byte(res.Body), &auth) != nil || auth.Ticket == "" {
		return GoogleResult{Status: 503}
	}
	u, err := url.Parse(auth.URL)
	host := "127.0.0.1:" + strconv.Itoa(port)
	if err != nil || u.Scheme != "https" || u.Host != "accounts.google.com" || u.User != nil || u.Path != "/o/oauth2/v2/auth" || u.Query().Get("redirect_uri") != "http://"+host+"/auth/google/callback" || u.Query().Get("state") == "" {
		return GoogleResult{Status: 503}
	}
	result := make(chan string, 1)
	server := &http.Server{Handler: googleCallbackHandler(host, u.Query().Get("state"), result), ReadHeaderTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 16384}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	runtime.BrowserOpenURL(d.ctx, auth.URL)
	select {
	case code := <-result:
		if code != "" {
			return GoogleResult{Status: 200, Ticket: auth.Ticket, Code: code}
		}
	case <-time.After(4 * time.Minute):
	case <-d.ctx.Done():
	}
	return GoogleResult{Status: 401}
}

// The listener shuts down as soon as the app receives the code. Keep the page
// self-contained, including its artwork and URL cleanup, with no follow-up fetches.
//
//go:embed google_return.html
var googleReturnHTML string

var googleReturn = template.Must(template.New("return").Parse(googleReturnHTML))

func googleCallbackHandler(host, state string, result chan<- string) http.Handler {
	var received atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := rand.Text()
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'")
		page := func(status int, cancelled bool) {
			w.WriteHeader(status)
			_ = googleReturn.Execute(w, struct {
				Nonce     string
				Cancelled bool
			}{nonce, cancelled})
		}
		q := r.URL.Query()
		if r.Method != "GET" || r.Host != host || r.URL.Path != "/auth/google/callback" || len(q["state"]) != 1 || q.Get("state") != state || len(q["code"]) > 1 || len(r.URL.RawQuery) > 8192 {
			page(http.StatusBadRequest, true)
			return
		}
		code := q.Get("code")
		if q.Has("error") {
			code = ""
		}
		if !received.CompareAndSwap(false, true) {
			page(http.StatusConflict, true)
			return
		}
		select {
		case result <- code:
			page(http.StatusOK, code == "")
		default:
			page(http.StatusConflict, true)
		}
	})
}
