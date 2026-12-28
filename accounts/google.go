package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const googleIssuer = "https://accounts.google.com"
const googleCookie = "__Host-" + database + "-google"
const googleCallback = "/auth/google/callback"

type googleConfig struct{ web, android, desktop, webSecret, desktopSecret string }
type googleClaims struct {
	Subject   string `json:"sub"`
	Name      string `json:"name"`
	Picture   string `json:"picture"`
	Presenter string `json:"azp"`
	Verified  bool   `json:"email_verified"`
}
type googleIdentity struct{ Subject, Name, Photo string }
type googleAttempt struct {
	platform, action, device, owner, session string
	state, nonce, verifier, redirect         string
	code                                     string
	expiry                                   time.Time
	enrollment                               *googleIdentity
}
type googleProvider struct {
	config  googleConfig
	keys    oidc.KeySet
	mu      sync.Mutex
	pending map[string]googleAttempt
	verify  func(context.Context, googleAttempt, string) (googleIdentity, error)
}

var clientPattern = regexp.MustCompile(`^([0-9]+)-[a-z0-9]+\.apps\.googleusercontent\.com$`)

// Local development reads only these five fields. No shell evaluation or
// environment mutation. Missing configuration leaves password sign-in available.
func readGoogle(path string) (googleConfig, error) {
	values := map[string]string{}
	if path != "" {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return googleConfig{}, nil
		}
		if err != nil {
			return googleConfig{}, err
		}
		for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && strings.HasPrefix(k, prefix+"_GOOGLE_") {
				values[k] = strings.TrimSpace(v)
			}
		}
	}
	get := func(k string) string {
		key := prefix + "_GOOGLE_" + k
		if path == "" {
			return os.Getenv(key)
		}
		return values[key]
	}
	c := googleConfig{get("WEB_CLIENT_ID"), get("ANDROID_CLIENT_ID"), get("DESKTOP_CLIENT_ID"), get("WEB_CLIENT_SECRET"), get("DESKTOP_CLIENT_SECRET")}
	if c == (googleConfig{}) && path == "" {
		return c, nil
	}
	w, a, d := clientPattern.FindStringSubmatch(c.web), clientPattern.FindStringSubmatch(c.android), clientPattern.FindStringSubmatch(c.desktop)
	if len(w) != 2 || len(a) != 2 || len(d) != 2 || w[1] != a[1] || a[1] != d[1] || c.web == c.android || c.web == c.desktop || c.desktop == c.android || c.webSecret == "" {
		return googleConfig{}, errors.New("invalid Google client settings")
	}
	return c, nil
}

var googleHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *service) configureGoogle(path string) error {
	c, err := readGoogle(path)
	if err != nil || c.web == "" {
		return err
	}
	g := &googleProvider{config: c, pending: map[string]googleAttempt{}, keys: oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), googleHTTP), "https://www.googleapis.com/oauth2/v3/certs")}
	g.verify = g.verifyToken
	s.google = g
	return nil
}

func (g *googleProvider) oauth(a googleAttempt) oauth2.Config {
	id, secret := g.config.web, g.config.webSecret
	if a.platform == "desktop" {
		id, secret = g.config.desktop, g.config.desktopSecret
	}
	return oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: a.redirect,
		Scopes:   []string{"openid", "profile", "email"},
		Endpoint: oauth2.Endpoint{AuthURL: googleIssuer + "/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}}
}

var deniedGoogle = errors.New("Google sign-in not verified")

func (g *googleProvider) verifyToken(ctx context.Context, a googleAttempt, raw string) (googleIdentity, error) {
	client := g.oauth(a)
	if a.platform != "android" {
		// Exchange only against Google's fixed endpoint, with the original redirect
		// and the one-use verifier. Never persist OAuth access or refresh tokens.
		token, err := client.Exchange(context.WithValue(ctx, oauth2.HTTPClient, googleHTTP), a.code, oauth2.VerifierOption(a.verifier))
		if err != nil {
			return googleIdentity{}, deniedGoogle
		}
		raw, _ = token.Extra("id_token").(string)
	}
	if raw == "" || len(raw) > 16384 {
		return googleIdentity{}, deniedGoogle
	}
	verifier := oidc.NewVerifier(googleIssuer, g.keys, &oidc.Config{ClientID: client.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})
	token, err := verifier.Verify(ctx, raw)
	if err != nil || token.Nonce == "" || token.Nonce != a.nonce || len(token.Audience) != 1 || token.IssuedAt.Before(time.Now().Add(-7*time.Minute)) || token.IssuedAt.After(time.Now().Add(time.Minute)) {
		return googleIdentity{}, deniedGoogle
	}
	var c googleClaims
	if token.Claims(&c) != nil || !c.Verified || c.Subject == "" || len(c.Subject) > 255 {
		return googleIdentity{}, deniedGoogle
	}
	if c.Presenter != "" && c.Presenter != client.ClientID && !(a.platform == "android" && c.Presenter == g.config.android) {
		return googleIdentity{}, deniedGoogle
	}
	id := googleIdentity{Subject: c.Subject}
	if validLabel(strings.TrimSpace(c.Name)) {
		id.Name = strings.TrimSpace(c.Name)
	}
	if a.action == "login" || a.action == "link" {
		id.Photo = googlePhoto(ctx, c.Picture)
	}
	return id, nil
}

// Cache only a small re-encoded image. Clients never load a tracking URL,
// and the service never follows a redirect to a user-selected destination.
func googlePhoto(ctx context.Context, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "lh3.googleusercontent.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 1024 || u.Path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return ""
	}
	res, err := googleHTTP.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 128<<10))
	if err != nil {
		return ""
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 256 || cfg.Height > 256 {
		return ""
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	var out bytes.Buffer
	if jpeg.Encode(&out, img, &jpeg.Options{Quality: 78}) != nil || out.Len() > 24000 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

func (g *googleProvider) save(a googleAttempt) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, p := range g.pending {
		if !p.expiry.After(now) {
			delete(g.pending, k)
		}
	}
	if len(g.pending) >= 512 {
		return ""
	}
	ticket := rand.Text() + rand.Text()
	g.pending[ticket] = a
	return ticket
}

func webTicket(r *http.Request) string {
	if c, err := r.Cookie(googleCookie); err == nil {
		return c.Value
	}
	return ""
}

func (s *service) callback(w http.ResponseWriter, r *http.Request) {
	g := s.google
	if g == nil || r.Method != "GET" || len(r.URL.RawQuery) > 8192 {
		http.NotFound(w, r)
		return
	}
	t := webTicket(r)
	q := r.URL.Query()
	g.mu.Lock()
	a, ok := g.pending[t]
	if !ok || a.platform != "web" || a.state == "" || q.Get("state") != a.state || a.code != "" || !a.expiry.After(time.Now()) {
		g.mu.Unlock()
		w.WriteHeader(400)
		return
	}
	a.code = q.Get("code")
	if a.code == "" || q.Get("error") != "" {
		a.code = "!cancel"
	}
	g.pending[t] = a
	g.mu.Unlock()
	http.Redirect(w, r, "/auth/google/done", http.StatusSeeOther)
}

type googleRequest struct {
	DeviceCode                                           string
	Platform, Action, Device                             string
	Port                                                 int
	Ticket, Code, Token, Username, Password, Replacement string
}

func (s *service) startGoogle(w http.ResponseWriter, r *http.Request, in googleRequest, owner, session string) int {
	a := googleAttempt{action: in.Action, platform: in.Platform, device: in.Device, owner: owner, session: session, state: rand.Text() + rand.Text(), nonce: rand.Text() + rand.Text(), verifier: oauth2.GenerateVerifier(), expiry: time.Now().Add(5 * time.Minute)}
	if !validLabel(a.device) {
		return 400
	}
	switch a.platform {
	case "desktop":
		if in.Port < 1024 || in.Port > 65535 {
			return 400
		}
		a.redirect = "http://127.0.0.1:" + strconv.Itoa(in.Port) + googleCallback
	case "web":
		a.redirect = s.origin + googleCallback
	case "android":
	default:
		return 400
	}
	t := s.google.save(a)
	if t == "" {
		return 429
	}
	if a.platform == "web" {
		http.SetCookie(w, &http.Cookie{Name: googleCookie, Value: t, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: 300})
	}
	if a.platform == "android" {
		return reply(w, map[string]string{"ticket": t, "client": s.google.config.web, "nonce": a.nonce})
	}
	c := s.google.oauth(a)
	auth := c.AuthCodeURL(a.state, oidc.Nonce(a.nonce), oauth2.S256ChallengeOption(a.verifier), oauth2.SetAuthURLParam("prompt", "select_account"))
	return reply(w, map[string]string{"ticket": t, "url": auth})
}
