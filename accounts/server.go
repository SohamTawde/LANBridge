// Optional account service. It has no access to pairing, desktop or Android storage.
package main

import (
	"context"
	"crypto/tls"
	"embed"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

//go:embed public/*
var public embed.FS

type service struct {
	google   *googleProvider
	users    *mongo.Collection
	origin   string
	register bool
	limits   limiter
	hashes   chan struct{}
	requests chan struct{}
}

func newService(ctx context.Context, db *mongo.Database, origin string, register bool) (*service, error) {
	users := db.Collection("accounts")
	indexes, err := users.Indexes().ListSpecifications(ctx)
	if err != nil {
		return nil, err
	}
	ready, googleIndex := false, false
	for _, idx := range indexes {
		if idx.Name == "google_subject" && idx.Unique != nil && *idx.Unique && idx.Sparse != nil && *idx.Sparse {
			googleIndex = true
		}
		if idx.Name == "session_lookup" {
			ready = true
		}
	}
	if !ready || !googleIndex {
		return nil, errors.New("missing account indexes")
	}
	return &service{users: users, origin: origin, register: register, hashes: make(chan struct{}, 3), requests: make(chan struct{}, 16)}, nil
}

func mongoOptions(raw string) (*options.ClientOptions, error) {
	fail := errors.New("expected authenticated MongoDB URI")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "mongodb" && u.Scheme != "mongodb+srv") || u.Host == "" || u.User.Username() == "" || u.Fragment != "" {
		return nil, fail
	}
	if p, _ := u.User.Password(); p == "" {
		return nil, fail
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fail
	}
	for k := range query {
		switch strings.ToLower(k) {
		case "authsource", "replicaset", "appname", "retrywrites":
		case "w":
			if len(query[k]) != 1 || query.Get(k) != "majority" {
				return nil, fail
			}
		case "tls":
			if len(query[k]) != 1 || query.Get(k) != "true" {
				return nil, fail
			}
		default:
			return nil, fail
		}
	}
	// Force certificate and hostname validation, including for non-SRV URIs.
	return options.Client().ApplyURI(raw).SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}).
		SetServerSelectionTimeout(5 * time.Second).SetMaxPoolSize(20).SetWriteConcern(writeconcern.Majority()), nil
}

func main() {
	if len(os.Args) == 2 && strings.HasPrefix(os.Args[1], "local-") {
		local(os.Args[1])
		return
	}
	env := func(key string) string { return os.Getenv(prefix + "_" + key) }
	origin := env("ORIGIN")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host {
		log.Fatal("Set the HTTPS origin without a path")
	}
	opt, err := mongoOptions(env("MONGODB_URI"))
	if err != nil {
		log.Fatal("Invalid database configuration")
	}
	client, err := mongo.Connect(opt)
	if err != nil {
		log.Fatal("Database configuration failed")
	}
	defer client.Disconnect(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == "migrate-db" {
			if err := migrate(ctx, client.Database(database)); err != nil {
				log.Fatal("Migration failed")
			}
			return
		}
		if len(os.Args) != 2 || os.Args[1] != "init-db" {
			log.Fatal("Expected init-db or no arguments")
		}
		if err := initialize(ctx, client.Database(database)); err != nil {
			log.Fatal("Provisioning failed. Check permissions and existing collections.")
		}
		log.Print("Provisioned account storage")
		return
	}
	app, err := newService(ctx, client.Database(database), origin, env("REGISTRATION") == "open")
	if err != nil {
		log.Fatal("Database unavailable. Check credentials, TLS and indexes. Run migrate-db on a previous deployment.")
	}
	if err := app.configureGoogle(""); err != nil {
		log.Fatal("Check Google OAuth client settings")
	}
	go app.cleanRemoteClips(context.Background())
	addr := env("LISTEN")
	if addr == "" {
		addr = defaultListen
	}
	srv := http.Server{Addr: addr, Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	log.Print("Starting HTTPS account service")
	if err := srv.ListenAndServeTLS(env("TLS_CERT"), env("TLS_KEY")); err != nil {
		log.Fatal("HTTPS startup or listener failed")
	}
}

const policy = "default-src 'none'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; media-src 'self' data: blob:; connect-src 'self'"

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), payment=(), microphone="+microphone)
	h.Set("Cache-Control", "no-store")
	if r.TLS == nil || "https://"+r.Host != s.origin {
		w.WriteHeader(403)
		return
	}
	h.Set("Strict-Transport-Security", "max-age=31536000")
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case googleCallback:
			s.callback(w, r)
		case "/auth/google/done":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, returnHTML())
		case "/google-close.js":
			w.Header().Set("Content-Type", "application/javascript")
			io.WriteString(w, "window.close()")
		default:
			s.site(w, r)
		}
		return
	}
	h.Set("Content-Type", "application/json")
	// No CORS. Even reads require a custom header. Mutations also require exact Origin.
	origin := r.Header.Get("Origin")
	if r.Header.Get("X-Requested-With") != prefix || (origin != "" && origin != s.origin) || (r.Method != "GET" && origin != s.origin) || r.URL.RawQuery != "" {
		w.WriteHeader(403)
		return
	}
	if r.Method != "GET" && r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(415)
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !s.limits.allow("ip:"+ip, 120) {
		w.WriteHeader(429)
		return
	}
	select {
	case s.requests <- struct{}{}:
		defer func() { <-s.requests }()
	default:
		w.WriteHeader(503)
		return
	}
	if status := s.api(w, r, ip); status != 0 {
		if status >= 500 {
			log.Print("Account request failed")
		}
		w.WriteHeader(status)
	}
}

// Serve only reviewed assets. No directory listing, build outputs or dotfiles.
func (s *service) site(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/" {
		path = "/index.html"
	}
	if path == "/app" && database == "scribbly" {
		http.Redirect(w, r, "/app/", 308)
		return
	}
	if path == "/app/" {
		path = "/app/index.html"
	}
	if path == "/account.js" || path == "/account.css" || path == "/remote.js" || path == "/product.js" || path == "/panel.js" || path == "/sync.js" {
		http.ServeFileFS(w, r, public, "public"+path)
		return
	}
	if !assets[path] {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(path, ".html") {
		page, err := os.ReadFile("../website" + path)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		h := strings.Replace(string(page), "<!-- optional-account -->", accountHTML(s.register), 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, h)
		return
	}
	http.ServeFile(w, r, "../website"+path)
}
