package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func providerFixture(t *testing.T) (*googleProvider, func(string, string, map[string]any) string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &googleProvider{config: googleConfig{web: "web", android: "android", desktop: "desktop", webSecret: "web-private", desktopSecret: "desktop-private"}, keys: &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, pending: map[string]googleAttempt{}}
	g.verify = g.verifyToken
	return g, func(nonce, subject string, extra map[string]any) string {
		claims := map[string]any{"iss": googleIssuer, "sub": subject, "name": "Local QA", "email_verified": true, "nonce": nonce, "aud": "web", "azp": "android", "iat": time.Now().Unix(), "exp": time.Now().Add(2 * time.Minute).Unix()}
		for k, v := range extra {
			claims[k] = v
		}
		s, err := jwt.Signed(signer).Claims(claims).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
}

func TestGoogleVerification(t *testing.T) {
	g, sign := providerFixture(t)
	a := googleAttempt{nonce: "once", platform: "android", action: "login"}
	if id, err := g.verify(context.Background(), a, sign("once", "test", nil)); err != nil || id.Subject != "test" {
		t.Fatal("valid local fixture rejected", err)
	}
	for _, bad := range []map[string]any{{"iss": "https://example.invalid"}, {"aud": "different"}, {"exp": 1}, {"nonce": "reused"}, {"sub": ""}, {"email_verified": false}, {"azp": "unknown"}, {"iat": 1}} {
		if _, err := g.verify(context.Background(), a, sign("once", "test", bad)); err == nil {
			t.Fatal("invalid claims accepted")
		}
	}
	_, foreign := providerFixture(t)
	if _, err := g.verify(context.Background(), a, foreign("once", "test", nil)); err == nil {
		t.Fatal("foreign signature accepted")
	}
}

func TestGoogleRedirect(t *testing.T) {
	g, _ := providerFixture(t)
	s := &service{origin: "https://localhost:8443", google: g}
	for _, platform := range []string{"web", "desktop"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", s.origin+"/api/google-start", nil)
		if s.startGoogle(w, r, googleRequest{Platform: platform, Action: "login", Device: "Test", Port: 4567}, "", "") != 0 {
			t.Fatal("start")
		}
		var start struct{ URL, Ticket string }
		if json.Unmarshal(w.Body.Bytes(), &start) != nil || strings.Contains(w.Body.String(), "-private") {
			t.Fatal("start response")
		}
		redirect, _ := url.Parse(start.URL)
		q := redirect.Query()
		target := s.origin + googleCallback
		if platform == "desktop" {
			target = "http://127.0.0.1:4567" + googleCallback
		}
		if q.Get("redirect_uri") != target || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == start.Ticket || q.Has("client_secret") {
			t.Fatal("invalid authorization parameters")
		}
		if platform == "desktop" {
			continue
		}
		callback := func(state string, withCookie bool, want int) {
			back := httptest.NewRequest("GET", target+"?code=test&state="+state, nil)
			if withCookie {
				back.AddCookie(w.Result().Cookies()[0])
			}
			out := httptest.NewRecorder()
			s.ServeHTTP(out, back)
			if out.Code != want {
				t.Fatal(out.Code, want)
			}
		}
		callback("other", true, 400)
		callback(q.Get("state"), false, 400)
		callback(q.Get("state"), true, 303)
		callback(q.Get("state"), true, 400)
	}
}

func TestGoogleMongo(t *testing.T) {
	port := os.Getenv("TEST_MONGO_PORT")
	if port == "" {
		t.Skip("requires disposable Mongo")
	}
	if strings.Trim(port, "0123456789") != "" {
		t.Fatal("invalid port")
	}
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:" + port + "/?directConnection=true").SetServerSelectionTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("qa_google_" + database + "_" + bson.NewObjectID().Hex())
	defer db.Drop(ctx)
	if err := initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	s, err := newService(ctx, db, "https://localhost:8444", true)
	if err != nil {
		t.Fatal(err)
	}
	g, sign := providerFixture(t)
	s.google = g
	var cookie *http.Cookie
	owner := ""
	call := func(method, route string, input any, want int) map[string]any {
		t.Helper()
		b, _ := json.Marshal(input)
		req := httptest.NewRequest(method, s.origin+"/api/"+route, strings.NewReader(string(b)))
		req.Header.Set("Origin", s.origin)
		req.Header.Set("X-Requested-With", prefix)
		req.Header.Set("X-Account", owner)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", route, w.Code, want)
		}
		for _, c := range w.Result().Cookies() {
			if c.Name == cookieName {
				cookie = c
			}
		}
		var result map[string]any
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	start := func(action, password, subject string) map[string]any {
		r := call("POST", "google-start", googleRequest{Action: action, Device: "Test phone", Platform: "android", Password: password}, 200)
		return map[string]any{"ticket": r["ticket"], "token": sign(r["nonce"].(string), subject, nil)}
	}
	login := start("login", "", "subject")
	result := call("POST", "google-finish", login, 200)
	call("POST", "google-finish", login, 401)
	call("POST", "google-enroll", googleRequest{Ticket: result["enroll"].(string), Username: "google_qa"}, 204)
	owner = "google_qa"
	a := call("GET", "session", nil, 200)
	if a["googleLinked"] != true || a["googleOnly"] != true || a["role"] != "member" || a["google"] != nil {
		t.Fatal("session fields")
	}
	// Simulate losing the original confirmed client and signing in again
	// on two devices. Neither code alone may establish trust.
	original := cookie
	call("POST", "google-finish", start("login", "", "subject"), 204)
	oldPhone := cookie
	call("POST", "refresh-code", map[string]any{}, 204)
	phone := cookie
	cookie = oldPhone
	call("GET", "session", nil, 401)
	call("POST", "google-finish", start("login", "", "subject"), 204)
	desktop := cookie
	approve := func(subject string, other *http.Cookie, want int) {
		t.Helper()
		proof := start("confirm", "", subject)
		proof["deviceCode"] = codeFor(digest(other.Value))
		call("POST", "google-finish", proof, want)
	}
	approve("different", phone, 403)
	approve("subject", desktop, 403)
	// A valid login may outlive its code. Only rotating the expired
	// code on the other device should let us complete verification.
	if _, err := s.users.UpdateOne(ctx, bson.M{"_id": owner, "sessions.digest": digest(phone.Value)}, bson.M{"$set": bson.M{"sessions.$.created": time.Now().Add(-11 * time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	approve("subject", phone, 403)
	cookie = phone
	call("POST", "refresh-code", map[string]any{}, 204)
	phone = cookie
	cookie = desktop
	approve("subject", phone, 204)
	approve("subject", phone, 403)
	var stored account
	if err := s.users.FindOne(ctx, bson.M{"_id": owner}).Decode(&stored); err != nil || len(stored.Sessions) != 3 || !stored.Sessions[1].Trusted || !stored.Sessions[2].Trusted {
		t.Fatal("both sign-ins should be confirmed")
	}
	call("POST", "refresh-code", map[string]any{}, 403)
	call("POST", "logout", map[string]any{}, 204)
	cookie = phone
	call("POST", "logout", map[string]any{}, 204)
	cookie = original
	// The fixture continues with an independent set of login tests.
	s.limits = limiter{}
	first := cookie
	call("POST", "logout", map[string]any{}, 204)
	creds := credentials{Username: owner, Password: "a disposable password!"}
	call("POST", "login", creds, 401)
	call("POST", "google-finish", start("login", "", "subject"), 204)
	call("POST", "google-finish", start("erase", "", "different"), 403)
	setPassword := start("password", "", "subject")
	setPassword["replacement"] = creds.Password
	call("POST", "google-finish", setPassword, 204)
	call("GET", "session", nil, 401)
	call("POST", "login", creds, 204)
	call("POST", "google-unlink", googleRequest{Password: creds.Password}, 204)
	call("POST", "login", creds, 204)
	call("POST", "google-start", googleRequest{Platform: "android", Action: "link", Device: "phone", Password: "incorrect password!"}, 401)
	link := start("link", creds.Password, "subject")
	good := cookie
	cookie = first
	call("POST", "google-finish", link, 403)
	cookie = good
	call("POST", "google-finish", link, 204)
	if call("GET", "session", nil, 200)["googleLinked"] != true {
		t.Fatal("not linked")
	}
	owner = "other_qa"
	call("POST", "register", credentials{Username: owner, Password: creds.Password}, 204)
	call("POST", "google-finish", start("link", creds.Password, "subject"), 409)
	if call("GET", "session", nil, 200)["googleLinked"] != false {
		t.Fatal("duplicate subject")
	}
}

type oauthTestTransport func(*http.Request) (*http.Response, error)

func (f oauthTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Exercise the real code exchange and ID-token verifier using a local test
// signer. This transport cannot make network requests.
func TestGoogleCodeExchange(t *testing.T) {
	g, sign := providerFixture(t)
	original := googleHTTP
	defer func() { googleHTTP = original }()
	for _, platform := range []string{"web", "desktop"} {
		t.Run(platform, func(t *testing.T) {
			audience, redirect := "web", "https://localhost:8443/auth/google/callback"
			if platform == "desktop" {
				audience = "desktop"
				redirect = "http://127.0.0.1:56321/auth/google/callback"
			}
			a := googleAttempt{platform: platform, action: "login", code: "test-code", nonce: "test-nonce", verifier: "temporary-verifier", redirect: redirect}
			token := sign(a.nonce, "sample", map[string]any{"aud": audience, "azp": audience})
			googleHTTP = &http.Client{Transport: oauthTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != "https://oauth2.googleapis.com/token" || r.ParseForm() != nil {
					t.Fatal("unexpected exchange endpoint")
				}
				for k, v := range map[string]string{"code": a.code, "code_verifier": a.verifier, "redirect_uri": redirect, "client_id": audience, "client_secret": audience + "-private", "grant_type": "authorization_code"} {
					if r.PostForm.Get(k) != v {
						t.Fatalf("wrong exchange field %s", k)
					}
				}
				payload, _ := json.Marshal(map[string]string{"token_type": "Bearer", "access_token": "unused", "id_token": token})
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})}
			got, err := g.verify(context.Background(), a, "")
			if err != nil || got.Subject != "sample" {
				t.Fatal("valid exchange rejected")
			}
			a.nonce = "another-session"
			if _, err := g.verify(context.Background(), a, ""); err == nil {
				t.Fatal("wrong nonce accepted")
			}
		})
	}
}
