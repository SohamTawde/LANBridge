package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AccountResult struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
}

const localAccountOrigin = "https://localhost:8443"

// Set once at build time for a deployed service. Never accept a URL from a peer.
var accountOrigin = localAccountOrigin

const accountApp = "LANBRIDGE"

var accountHTTP struct {
	sync.Mutex
	client *http.Client
}

func accountRoute(method, route string) bool {
	switch method + " " + route {
	case "PUT remote-key", "POST remote-clip", "DELETE remote-clip",
		"GET google-config", "POST google-start", "POST google-finish", "POST google-enroll", "POST google-unlink", "GET session", "GET devices", "GET data", "GET stats", "PUT data", "DELETE data", "PUT profile",
		"POST register", "POST login", "POST logout", "POST revoke", "POST password", "POST erase",
		"POST refresh-code", "POST confirm-pair", "POST presence", "POST verify-device", "POST remove-device":
		return true
	case "GET sync", "PUT sync", "DELETE sync":
		return accountApp == "SCRIBBLY"
	}
	return false
}

// Only the bundled account UI needs this bridge. Never accept an arbitrary URL,
// return response headers or expose a session credential to JavaScript.
func (d *Desktop) Account(route, method, owner, data string) AccountResult {
	if !accountRoute(method, route) || len(data) > 10<<20 || len(owner) > 32 {
		return AccountResult{Status: 400}
	}
	accountHTTP.Lock()
	defer accountHTTP.Unlock()
	if accountHTTP.client == nil {
		var roots *x509.CertPool
		if accountOrigin == localAccountOrigin {
			dir := os.Getenv("LOCALAPPDATA")
			if !filepath.IsAbs(dir) {
				return AccountResult{}
			}
			pem, err := os.ReadFile(filepath.Join(dir, accountApp+"-Local", "issuer.crt"))
			roots = x509.NewCertPool()
			if err != nil || !roots.AppendCertsFromPEM(pem) {
				return AccountResult{}
			}
		} else if u, err := url.Parse(accountOrigin); err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || accountOrigin != "https://"+u.Host {
			return AccountResult{}
		}
		jar, err := cookiejar.New(nil)
		if err != nil {
			return AccountResult{}
		}
		restoreSession(jar)
		accountHTTP.client = &http.Client{Jar: jar, Timeout: 40 * time.Second,
			Transport:     &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	req, err := http.NewRequest(method, accountOrigin+"/api/"+route, strings.NewReader(data))
	if err != nil {
		return AccountResult{}
	}
	req.Header.Set("Origin", accountOrigin)
	req.Header.Set("X-Requested-With", accountApp)
	req.Header.Set("X-Account", owner)
	req.Header.Set("Content-Type", "application/json")
	res, err := accountHTTP.client.Do(req)
	if err != nil {
		return AccountResult{}
	}
	defer res.Body.Close()
	rememberSession(res, route, accountHTTP.client.Jar)
	result := AccountResult{Status: res.StatusCode}
	if res.StatusCode == 200 {
		b, err := io.ReadAll(io.LimitReader(res.Body, 11<<20))
		if err != nil {
			return AccountResult{}
		}
		result.Body = string(b)
	}
	return result
}
