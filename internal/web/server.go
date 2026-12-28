// Package web serves the embedded companion to QR-paired LAN browsers.
package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/soham/lanbridge/internal/clipboard"
	"github.com/soham/lanbridge/internal/discovery"
	"github.com/soham/lanbridge/internal/pairing"
	"github.com/soham/lanbridge/internal/transfer"
	"nhooyr.io/websocket"
)

//go:embed assets/*
var assets embed.FS

type Settings struct {
	Name, Dir    string
	AllowPublic  bool
	AutoAccept   int64
	ConfirmFiles bool
	Tokens       *pairing.Tokens
	Apply        func(context.Context, string) error
	Approve      func(context.Context, transfer.Offer) bool
	Received     func(string, int64)
}
type Entry struct {
	ID, Kind, Name string
	Direction      string `json:",omitempty"`
	Size           int64
	Time           time.Time
	data           []byte
	path           string
	info           os.FileInfo
}
type Progress struct {
	ID, Name, Direction string
	Bytes, Total        int64
}

const (
	toPhone   = "to-phone"
	toDesktop = "to-desktop"
)

type session struct {
	invitation string
	sockets    int
	expires    time.Time
	done       chan struct{}
}

type Server struct {
	sessions    map[string]session
	certificate tls.Certificate
	cfg         Settings
	key         [32]byte
	mu          sync.Mutex
	recent      []Entry
	latest      string
	progress    map[string]Progress
	changed     chan struct{}
	online      int
}

func New(cfg Settings) (*Server, error) {
	s := &Server{cfg: cfg, sessions: make(map[string]session), changed: make(chan struct{}), progress: map[string]Progress{}}
	if err := s.initTLS(); err != nil {
		return nil, err
	}
	_, e := rand.Read(s.key[:])
	return s, e
}
func randomID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func (s *Server) notify() { close(s.changed); s.changed = make(chan struct{}) }

// InvitationID correlates a displayed QR code with a live companion. Never
// include the single-use URL or the session cookie in dashboard snapshots.
func InvitationID(token string) string {
	sum := sha256.Sum256([]byte("lanbridge/qr/" + strings.ToLower(token)))
	return hex.EncodeToString(sum[:16])
}

func (s *Server) ConnectedInvitations() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	now := time.Now()
	for _, entry := range s.sessions {
		if entry.sockets > 0 && entry.expires.After(now) {
			ids = append(ids, entry.invitation)
		}
	}
	sort.Strings(ids)
	return ids
}

func (s *Server) Online() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.online > 0 }
func (s *Server) add(e Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.ID = randomID()
	e.Time = time.Now().UTC()
	if e.Kind == "text" || e.Kind == "image" {
		s.latest = e.ID
	}
	s.recent = append([]Entry{e}, s.recent...)
	if len(s.recent) > 25 {
		s.recent[25] = Entry{}
		s.recent = s.recent[:25]
	}
	s.notify()
}
func (s *Server) Clipboard(i clipboard.Item) {
	kind, name := "text", ""
	if i.Format == clipboard.PNG {
		kind, name = "image", "Clipboard image.png"
	} else {
		preview := []rune(string(i.Data))
		name = string(preview[:min(100, len(preview))])
	}
	s.add(Entry{Kind: kind, Name: name, Size: int64(len(i.Data)), data: append([]byte(nil), i.Data...)})
}
func (s *Server) File(path string) error {
	return s.file(path, toPhone)
}
func (s *Server) file(path, direction string) error {
	st, e := os.Stat(path)
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return errors.New("expected regular file")
	}
	s.add(Entry{Kind: "file", Name: filepath.Base(path), Direction: direction, path: path, info: st, Size: st.Size()})
	return nil
}

func (s *Server) Transfers() []Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transfersLocked()
}

func (s *Server) transfersLocked() []Progress {
	progress := make([]Progress, 0, len(s.progress))
	for _, p := range s.progress {
		progress = append(progress, p)
	}
	return progress
}

func (s *Server) reportProgress(p Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.progress[p.ID] = p
	s.notify()
}

func (s *Server) finishProgress(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.progress, id)
	s.notify()
}
func (s *Server) sign(v string) string {
	m := hmac.New(sha256.New, s.key[:])
	m.Write([]byte(v))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
func (s *Server) expiry(r *http.Request) time.Time {
	c, e := r.Cookie("lb_session")
	if e != nil {
		return time.Time{}
	}
	v, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(v))) {
		return time.Time{}
	}
	stamp, _, _ := strings.Cut(v, "-")
	n, e := strconv.ParseInt(stamp, 10, 64)
	if e != nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.sessions[v]; ok && entry.expires.Unix() == n {
		return entry.expires
	}
	return time.Time{}
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	root, _ := fs.Sub(assets, "assets")
	mux.Handle("GET /", http.FileServer(http.FS(root)))
	mux.HandleFunc("GET /ws", s.socket)
	mux.HandleFunc("POST /api/upload", s.upload)
	mux.HandleFunc("GET /api/files/{id}", s.download)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		src, e := netip.ParseAddrPort(r.RemoteAddr)
		if e != nil || !(src.Addr().IsLoopback() || discovery.AllowedAddr(src.Addr(), s.cfg.AllowPublic)) {
			http.Error(w, "LAN access required", 403)
			return
		}
		if r.TLS == nil {
			http.Error(w, "HTTPS required", 403)
			return
		}
		if r.URL.Path == "/pair" && r.Method == "GET" {
			token := r.URL.Query().Get("t")
			if !s.cfg.Tokens.Consume(token) {
				http.Error(w, "Invitation expired or already used. Run lanbridge qr on your desktop.", 403)
				return
			}
			exp := time.Now().Add(12 * time.Hour)
			val := fmt.Sprintf("%d-%s", exp.Unix(), randomID())
			s.mu.Lock()
			for k, entry := range s.sessions {
				if !entry.expires.After(time.Now()) {
					delete(s.sessions, k)
				}
			}
			s.sessions[val] = session{invitation: InvitationID(token), expires: exp, done: make(chan struct{})}
			s.mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: "lb_session", Value: val + "." + s.sign(val), Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: true, Expires: exp})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !s.expiry(r).After(time.Now()) {
			http.Error(w, "Scan a fresh QR code from lanbridge qr on the desktop.", 401)
			return
		}
		if r.Method == "POST" || r.URL.Path == "/ws" {
			if r.Header.Get("Origin") != "https://"+r.Host {
				http.Error(w, "Companion origin required", 403)
				return
			}
		}
		if r.Method == "POST" && r.URL.Path == "/api/disconnect" {
			cookie, _ := r.Cookie("lb_session")
			id, _, _ := strings.Cut(cookie.Value, ".")
			s.mu.Lock()
			if entry, ok := s.sessions[id]; ok {
				close(entry.done)
				delete(s.sessions, id)
			}
			s.mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: "lb_session", Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	srv := http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute, BaseContext: func(net.Listener) context.Context { return ctx }}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	e := srv.Serve(tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{s.certificate}, MinVersion: tls.VersionTLS12}))
	if errors.Is(e, http.ErrServerClosed) {
		return ctx.Err()
	}
	return e
}
func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	c, e := websocket.Accept(w, r, nil)
	if e != nil {
		return
	}
	defer c.CloseNow()
	cookie, _ := r.Cookie("lb_session")
	id, _, _ := strings.Cut(cookie.Value, ".")
	s.mu.Lock()
	entry, ok := s.sessions[id]
	if !ok || !entry.expires.After(time.Now()) {
		s.mu.Unlock()
		return
	}
	entry.sockets++
	s.sessions[id] = entry
	s.online++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.online--
		if live, exists := s.sessions[id]; exists {
			live.sockets--
			s.sessions[id] = live
		}
	}()
	ctx, cancel := context.WithDeadline(r.Context(), entry.expires)
	go func() {
		select {
		case <-entry.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	defer cancel()
	c.SetReadLimit(6*(1<<20) + 128)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		for {
			typ, b, e := c.Read(ctx)
			if e != nil {
				return
			}
			var msg struct{ Text *string }
			if typ != websocket.MessageText || json.Unmarshal(b, &msg) != nil || msg.Text == nil || len(*msg.Text) > 1<<20 {
				c.Close(websocket.StatusPolicyViolation, "Invalid clipboard message")
				return
			}
			result := "Sent to desktop"
			if e = s.cfg.Apply(ctx, *msg.Text); e != nil {
				result = "Desktop clipboard unavailable or paused"
			}
			b, _ = json.Marshal(map[string]string{"notice": result})
			if e = c.Write(ctx, websocket.MessageText, b); e != nil {
				return
			}
		}
	}()
	defer func() { cancel(); c.CloseNow(); <-done }()
	for {
		s.mu.Lock()
		change := s.changed
		b, _ := json.Marshal(struct {
			Device, Latest string
			Items          []Entry
			Transfers      []Progress
		}{s.cfg.Name, s.latest, s.recent, s.transfersLocked()})
		s.mu.Unlock()
		tx, stop := context.WithTimeout(ctx, 5*time.Second)
		e = c.Write(tx, websocket.MessageText, b)
		stop()
		if e != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-change:
		}
	}
}
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var entry Entry
	for _, e := range s.recent {
		if e.ID == r.PathValue("id") {
			entry = e
			break
		}
	}
	s.mu.Unlock()
	if entry.ID == "" {
		http.NotFound(w, r)
		return
	}
	switch entry.Kind {
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(entry.data)
	case "image":
		w.Header().Set("Content-Type", "image/png")
		w.Write(entry.data)
	default:
		f, e := os.Open(entry.path)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !os.SameFile(st, entry.info) || st.Size() != entry.Size || !st.ModTime().Equal(entry.info.ModTime()) {
			http.Error(w, "File has changed", 410)
			return
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": entry.Name}))
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.Method != http.MethodGet || entry.Direction != toPhone {
			http.ServeContent(w, r, entry.Name, st.ModTime(), f)
			return
		}
		writer := &progressWriter{ResponseWriter: w, server: s,
			progress: Progress{ID: randomID(), Name: entry.Name, Direction: toPhone, Total: entry.Size}}
		defer func() {
			if writer.active {
				s.finishProgress(writer.progress.ID)
			}
		}()
		http.ServeContent(writer, r, entry.Name, st.ModTime(), f)
	}
}

type progressWriter struct {
	http.ResponseWriter
	server   *Server
	progress Progress
	last     time.Time
	active   bool
}

func (w *progressWriter) WriteHeader(status int) {
	w.active = status == http.StatusOK || status == http.StatusPartialContent
	if length, err := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64); err == nil {
		w.progress.Total = length
	}
	w.ResponseWriter.WriteHeader(status)
	if w.active {
		w.server.reportProgress(w.progress)
	}
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if w.active {
		w.progress.Bytes += int64(n)
		if time.Since(w.last) > 150*time.Millisecond {
			w.server.reportProgress(w.progress)
			w.last = time.Now()
		}
	}
	return n, err
}
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	size, e := strconv.ParseInt(r.Header.Get("X-File-Size"), 10, 64)
	if e != nil || size < 0 || size > 1<<40 {
		http.Error(w, "Invalid file size", 400)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, size+(64<<10))
	mr, e := r.MultipartReader()
	if e != nil {
		http.Error(w, "Expected multipart file", 400)
		return
	}
	part, e := mr.NextPart()
	if e != nil || part.FormName() != "file" || !transfer.SafeName(part.FileName()) {
		http.Error(w, "Invalid filename", 400)
		return
	}
	name := part.FileName()
	id := randomID()
	if (s.cfg.ConfirmFiles || size > s.cfg.AutoAccept) && (s.cfg.Approve == nil || !s.cfg.Approve(r.Context(), transfer.Offer{ID: id, Name: name, Size: size})) {
		http.Error(w, "Desktop declined file", 403)
		return
	}
	if e = os.MkdirAll(s.cfg.Dir, 0700); e != nil {
		http.Error(w, "Download directory unavailable", 500)
		return
	}
	f, e := os.CreateTemp(s.cfg.Dir, ".lanbridge-mobile-*.part")
	if e != nil {
		http.Error(w, "Cannot create download", 500)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	progress := Progress{ID: id, Name: name, Direction: toDesktop, Total: size}
	s.reportProgress(progress)
	defer s.finishProgress(id)
	var n int64
	var last time.Time
	buf := make([]byte, 64<<10)
	reader := io.LimitReader(part, size+1)
	for {
		count, err := reader.Read(buf)
		if count > 0 {
			n += int64(count)
			if n > size {
				http.Error(w, "Size mismatch", 400)
				return
			}
			if _, e = f.Write(buf[:count]); e != nil {
				http.Error(w, "Cannot save file", 500)
				return
			}
			if time.Since(last) > 150*time.Millisecond {
				progress.Bytes = n
				s.reportProgress(progress)
				last = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, "Incomplete upload", 400)
			return
		}
	}
	if _, e = mr.NextPart(); e != io.EOF || n != size {
		http.Error(w, "Expected one complete file", 400)
		return
	}
	if e = f.Sync(); e == nil {
		e = f.Close()
	}
	if e != nil {
		http.Error(w, "Cannot finish file", 500)
		return
	}
	path, e := transfer.Publish(f.Name(), s.cfg.Dir, name)
	if e != nil {
		http.Error(w, "Cannot publish file", 500)
		return
	}
	if e = s.file(path, toDesktop); e != nil {
		http.Error(w, "Cannot index file", 500)
		return
	}
	if s.cfg.Received != nil {
		s.cfg.Received(filepath.Base(path), n)
	}
	w.WriteHeader(http.StatusCreated)
}
