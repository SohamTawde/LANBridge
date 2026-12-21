package web

import (
	"bytes"
	"context"
	"github.com/soham/lanbridge/internal/pairing"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPairedUpload(t *testing.T) {
	tokens := new(pairing.Tokens)
	dir := t.TempDir()
	s, e := New(Settings{Dir: dir, Tokens: tokens, AutoAccept: 4, Apply: func(context.Context, string) error { return nil }})
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewTLSServer(s.Handler())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: server.Client().Transport, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, want int) {
		t.Helper()
		r, e := client.Get(server.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("status %d want %d", r.StatusCode, want)
		}
	}
	get("/", 401)
	token, e := tokens.Issue()
	if e != nil {
		t.Fatal(e)
	}
	get("/pair?t="+token, 303)
	get("/pair?t="+token, 403)
	get("/", 200)
	upload := func(origin, size, body string, want int) {
		t.Helper()
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		p, _ := form.CreateFormFile("file", "hello.txt")
		io.WriteString(p, body)
		form.Close()
		req, _ := http.NewRequest("POST", server.URL+"/api/upload", &buf)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("X-File-Size", size)
		req.Header.Set("Origin", origin)
		r, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("upload status %d want %d", r.StatusCode, want)
		}
	}
	upload("http://other.invalid", "2", "ok", 403)
	upload(server.URL, "5", "hello", 403)
	upload(server.URL, "1", "ok", 400)
	upload(server.URL, "3", "ok", 400)
	files, e := os.ReadDir(dir)
	if e != nil || len(files) != 0 {
		t.Fatal("partial file remained", files, e)
	}
	upload(server.URL, "2", "ok", 201)
	upload(server.URL, "2", "ok", 201)
	b, e := os.ReadFile(filepath.Join(dir, "hello (1).txt"))
	if e != nil || string(b) != "ok" {
		t.Fatal(string(b), e)
	}
	s.mu.Lock()
	uploaded := s.recent[0]
	s.mu.Unlock()
	if uploaded.Direction != toDesktop {
		t.Fatalf("phone upload direction = %q, want %q", uploaded.Direction, toDesktop)
	}
	get("/api/files/"+uploaded.ID, 200)
	if e := s.File(filepath.Join(dir, "hello.txt")); e != nil {
		t.Fatal(e)
	}
	s.mu.Lock()
	shared := s.recent[0]
	s.mu.Unlock()
	if shared.Direction != toPhone {
		t.Fatalf("desktop share direction = %q, want %q", shared.Direction, toPhone)
	}
	get("/api/files/"+shared.ID, 200)
	get("/api/files/missing", 404)
	req, err := http.NewRequest("POST", server.URL+"/api/disconnect", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", server.URL)
	saved := jar.Cookies(req.URL)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.Status)
	}
	jar.SetCookies(req.URL, saved)
	get("/", 401)
}
