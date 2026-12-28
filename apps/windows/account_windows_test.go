package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAccountMethods(t *testing.T) {
	for _, route := range []string{"../index.html", "session?secret", "https://other.example/", "logout", "sync/"} {
		if accountRoute("GET", route) {
			t.Fatal("accepted invalid endpoint")
		}
	}
	if accountRoute("GET", "sync") != (accountApp == "SCRIBBLY") {
		t.Fatal("sync scope")
	}
}

func TestLocalAccountClient(t *testing.T) {
	if os.Getenv("TEST_LOCAL_ACCOUNTS") != "1" {
		t.Skip("requires the local account service")
	}
	savedPath := accountSessionPath
	accountSessionPath = t.TempDir() + "/qa.dpapi"
	original := accountHTTP.client
	accountHTTP.client = nil
	t.Cleanup(func() { accountSessionPath = savedPath; accountHTTP.client = original })
	client := new(Desktop)
	user := "qa" + strings.ToLower(rand.Text())[:18]
	password := rand.Text()
	send := func(route, method string, payload any, want int) {
		t.Helper()
		data := ""
		if payload != nil {
			b, _ := json.Marshal(payload)
			data = string(b)
		}
		r := client.Account(route, method, user, data)
		if r.Status != want {
			t.Fatalf("unexpected %s status %d", route, r.Status)
		}
	}
	send("register", "POST", map[string]string{"username": user, "password": password, "device": "Windows QA"}, 204)
	defer func() {
		send("erase", "POST", map[string]string{"password": password}, 204)
		accountHTTP.client = nil
		send("session", "GET", nil, 401)
	}()
	send("session", "GET", nil, 200)
	send("profile", "PUT", map[string]string{"name": "Local preview", "avatar": "sun"}, 204)
	send("devices", "GET", nil, 200)
	accountHTTP.client = nil
	send("session", "GET", nil, 200)
	send("logout", "POST", nil, 204)
	accountHTTP.client = nil
	send("session", "GET", nil, 401)
	send("login", "POST", map[string]string{"username": user, "password": password, "device": "Windows QA"}, 204)
	if accountApp == "SCRIBBLY" {
		send("sync", "GET", nil, 200)
	}
}

func TestStoredAccountSession(t *testing.T) {
	previous := accountSessionPath
	accountSessionPath = t.TempDir() + "/qa.dpapi"
	t.Cleanup(func() { accountSessionPath = previous })
	origin, _ := url.Parse(accountOrigin)
	cookie := http.Cookie{Name: accountSessionName, Path: "/", HttpOnly: true, Secure: true, Value: strings.Repeat("a", 43), Expires: time.Now().Add(time.Hour)}
	res := &http.Response{StatusCode: 200, Header: http.Header{}}
	jar, _ := cookiejar.New(nil)
	res.Header.Set("Set-Cookie", "google-ticket=temporary; Path=/; HttpOnly; Secure")
	rememberSession(res, "google-start", jar)
	if _, err := os.Stat(accountSessionPath); !os.IsNotExist(err) {
		t.Fatal("unexpected OAuth credential persisted")
	}
	res.Header.Set("Set-Cookie", cookie.String())
	rememberSession(res, "devices", jar)
	blob, err := os.ReadFile(accountSessionPath)
	if err != nil || len(blob) == 0 || bytes.Contains(blob, []byte(cookie.Value)) {
		t.Fatal("protected save failed")
	}
	restoreSession(jar)
	if saved := jar.Cookies(origin); len(saved) != 1 || saved[0].Value != cookie.Value {
		t.Fatal("session unavailable after restart")
	}
	// A failed reauthentication is recoverable. Revocation is definitive.
	res.StatusCode = 401
	res.Header.Del("Set-Cookie")
	rememberSession(res, "confirm-pair", jar)
	if _, err := os.Stat(accountSessionPath); err != nil {
		t.Fatal("reauthentication lost valid sign-in")
	}
	rememberSession(res, "session", jar)
	if len(jar.Cookies(origin)) != 0 {
		t.Fatal("revoked session retained")
	}
	restoreSession(jar)
	if len(jar.Cookies(origin)) != 0 {
		t.Fatal("revoked session restored")
	}
	if err := os.WriteFile(accountSessionPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	restoreSession(jar)
	if len(jar.Cookies(origin)) != 0 {
		t.Fatal("invalid session restored")
	}
}
