package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Cache only our own session. OAuth tickets and sync credentials never go here.
var accountSessionName = "__Host-" + strings.ToLower(accountApp) + "-session"
var accountSessionPath = func() string {
	root, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(root) {
		return ""
	}
	return filepath.Join(root, accountApp, "Auth", "session.dpapi")
}()

type savedSession struct {
	Value   string
	Expires time.Time
}

func sessionBlob(data []byte, seal bool) ([]byte, error) {
	entropy := []byte(accountApp + "|" + accountOrigin + "|session-v1")
	return protectUserData(data, entropy, seal)
}

func restoreSession(jar http.CookieJar) {
	path := accountSessionPath
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return
	}
	buf, err := os.ReadFile(path)
	if err != nil || len(buf) == 0 {
		return
	}
	plain, err := sessionBlob(buf, false)
	if err != nil {
		return
	}
	defer clear(plain)
	var s savedSession
	if json.Unmarshal(plain, &s) != nil || len(s.Value) != 43 || !s.Expires.After(time.Now()) {
		os.Remove(path)
		return
	}
	origin, _ := url.Parse(accountOrigin)
	jar.SetCookies(origin, []*http.Cookie{{Name: accountSessionName, Value: s.Value, Path: "/", HttpOnly: true, Secure: true, Expires: s.Expires, SameSite: http.SameSiteStrictMode}})
}

func rememberSession(res *http.Response, route string, jar http.CookieJar) {
	path := accountSessionPath
	if res.StatusCode == http.StatusUnauthorized && route == "session" {
		origin, _ := url.Parse(accountOrigin)
		jar.SetCookies(origin, []*http.Cookie{{Name: accountSessionName, Path: "/", Secure: true, MaxAge: -1}})
		os.Remove(path)
		return
	}
	for _, cookie := range res.Cookies() {
		if cookie.Name != accountSessionName || cookie.Path != "/" || cookie.Domain != "" || !cookie.HttpOnly || !cookie.Secure {
			continue
		}
		if cookie.MaxAge < 0 || !cookie.Expires.After(time.Now()) || len(cookie.Value) != 43 || !writeSession(path, savedSession{cookie.Value, cookie.Expires}) {
			// Do not leave another account's credential after a failed save.
			os.Remove(path)
		}
	}
}

func writeSession(path string, s savedSession) bool {
	if path == "" {
		return false
	}
	plain, err := json.Marshal(s)
	if err != nil {
		return false
	}
	defer clear(plain)
	blob, err := sessionBlob(plain, true)
	if err != nil {
		return false
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".signin-")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(blob)
	closeErr := f.Close()
	return writeErr == nil && closeErr == nil && os.Rename(f.Name(), path) == nil
}

func protectUserData(data, entropy []byte, seal bool) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	context := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, &context, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &context, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return append([]byte(nil), buf...), nil
}
