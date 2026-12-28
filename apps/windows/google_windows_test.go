package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoopbackCallback(t *testing.T) {
	result := make(chan string, 1)
	h := googleCallbackHandler("127.0.0.1:43210", "one-time", result)
	for _, target := range []string{"http://example.test/auth/google/callback?state=one-time", "http://127.0.0.1:43210/auth/google/callback?state=wrong", "http://127.0.0.1:43210/other?state=one-time", "http://127.0.0.1:43210/auth/google/callback?state=one-time&state=other"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
		if w.Code != 400 || len(result) != 0 {
			t.Fatal("invalid callback accepted")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:43210/auth/google/callback?state=one-time&code=sample", nil))
	if w.Code != 200 || len(result) != 1 || <-result != "sample" {
		t.Fatal("valid callback failed")
	}
	if !strings.Contains(w.Body.String(), "Return to ") || !strings.Contains(w.Body.String(), "history.replaceState") || strings.Contains(w.Body.String(), "sample") || strings.Contains(w.Body.String(), "one-time") {
		t.Fatal("expected a clean branded return page without OAuth parameters")
	}
	policy := w.Header().Get("Content-Security-Policy")
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(policy, "script-src 'nonce-") || strings.Contains(policy, "unsafe-inline") {
		t.Fatal("missing return page protections")
	}
	again := httptest.NewRecorder()
	h.ServeHTTP(again, httptest.NewRequest("GET", "http://127.0.0.1:43210/auth/google/callback?state=one-time&code=sample", nil))
	if again.Code != 409 || len(result) != 0 {
		t.Fatal("callback was reused")
	}
}

func TestLoopbackCancelled(t *testing.T) {
	result := make(chan string, 1)
	h := googleCallbackHandler("127.0.0.1:43210", "one-time", result)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:43210/auth/google/callback?state=one-time&error=access_denied", nil))
	if w.Code != 200 || len(result) != 1 || <-result != "" || !strings.Contains(w.Body.String(), "Sign-in interrupted") || strings.Contains(w.Body.String(), "access_denied") {
		t.Fatal("expected a cancellation page without provider details")
	}
}
