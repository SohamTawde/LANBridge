package web

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"github.com/soham/lanbridge/internal/pairing"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMobileTLS(t *testing.T) {
	s, err := New(Settings{Tokens: new(pairing.Tokens)})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.cfg.Tokens.Issue()
	if err != nil {
		t.Fatal(err)
	}
	path := "/pair?t=" + token
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	req.RemoteAddr = "127.0.0.1:1234"
	s.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("HTTP pairing returned %d", w.Code)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Serve(ctx, l)
	cert, err := x509.ParseCertificate(s.certificate.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get("https://" + l.Addr().String() + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	hash := sha256.Sum256(res.TLS.PeerCertificates[0].Raw)
	if hex.EncodeToString(hash[:]) != s.Fingerprint() {
		t.Fatal("invitation fingerprint mismatch")
	}
	if res.StatusCode != 303 || len(res.Cookies()) != 1 || !res.Cookies()[0].Secure || !res.Cookies()[0].HttpOnly {
		t.Fatal("expected protected session")
	}
}
