package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestPolicy(t *testing.T) {
	for _, uri := range []string{"", "mongodb://localhost", "mongodb://a:b@localhost/?tls=false", "mongodb+srv://a:b@localhost/?tlsInsecure=true", "mongodb://a:b@localhost/?tlsAllowInvalidCertificates=true"} {
		if _, err := mongoOptions(uri); err == nil {
			t.Fatal("unsafe configuration accepted")
		}
	}
	o, err := mongoOptions("mongodb://user:test@localhost/?authSource=admin")
	if err != nil || o.TLSConfig == nil || o.TLSConfig.InsecureSkipVerify {
		t.Fatal("TLS required")
	}
	s := service{origin: "https://example.test"}
	for _, path := range []string{"/", "/api/session", "/../go.mod", "/.env", "/downloads/SHA256SUMS", "/account.js", "/account.css", "/product.js", "/panel.js"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", s.origin+path, nil)
		s.ServeHTTP(w, r)
		want := 404
		if assets[path] || path == "/" || strings.HasSuffix(path, ".js") || path == "/account.css" {
			want = 200
		}
		if path == "/api/session" {
			want = 403
		}
		if w.Code != want || w.Header().Get("Content-Security-Policy") != policy || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal(path, w.Code)
		}
	}
	var l limiter
	if !l.allow("x", 1) || l.allow("x", 1) {
		t.Fatal("rate cap")
	}
	l.until = time.Now().Add(-time.Minute)
	if !l.allow("x", 1) {
		t.Fatal("rate window")
	}
	for _, bad := range []string{`{"scribbly":1,"notes":[]}`, `{"$ne":null}`, `[""]`, `["a","A"]`, `{"role":"admin"}`} {
		if validated([]byte(bad)) != nil {
			t.Fatal("unexpected data")
		}
	}
}
func TestMongo(t *testing.T) {
	port := os.Getenv("TEST_MONGO_PORT")
	if port == "" {
		t.Skip("use an isolated local mongod with TEST_MONGO_PORT")
	}
	if strings.Trim(port, "0123456789") != "" {
		t.Fatal("loopback port required")
	}
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:" + port + "/?directConnection=true").SetServerSelectionTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("qa_" + database + "_" + bson.NewObjectID().Hex())
	defer db.Drop(ctx)
	if err := initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	app, err := newService(ctx, db, "https://example.test", false)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(app)
	app.origin = "https://" + srv.Listener.Addr().String()
	srv.StartTLS()
	defer srv.Close()
	// Hit the HTTPS handler with real MongoDB filters and disposable credentials.
	var cookie *http.Cookie
	user := "alice"
	origin := srv.URL
	call := func(method, path, body string, want int) string {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+"/api/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", prefix)
		req.Header.Set("X-Account", user)
		req.Header.Set("Origin", origin)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d", method, path, res.StatusCode, want)
		}
		if res.TLS == nil || res.TLS.Version < tls.VersionTLS12 {
			t.Fatal("TLS")
		}
		for _, c := range res.Cookies() {
			if c.Name != cookieName || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
				t.Fatal("cookie")
			}
			cookie = c
		}
		return string(data)
	}
	login := `{"username":"Alice","password":"not a real password!"}`
	call("GET", "session", "", 401)
	call("POST", "register", login, 403)
	srv.Close()
	app.register = true
	srv = httptest.NewUnstartedServer(app)
	app.origin = "https://" + srv.Listener.Addr().String()
	srv.StartTLS()
	defer srv.Close()
	origin = "https://other.test"
	call("POST", "register", login, 403)
	origin = srv.URL
	call("POST", "register", `{"username":"alice","password":"not a real password!","role":"admin"}`, 400)
	call("POST", "register", login, 204)
	alice := cookie
	call("POST", "register", login, 409)
	call("GET", "stats", "", 403)
	call("PUT", "data", `{"revision":0,"data":{"notes":[]}}`, 400)
	call("PUT", "data", strings.Repeat(" ", int(bodyLimit)+1), 413)
	data := `{"revision":0,"data":` + sample + `}`
	call("GET", "devices", "", 200)
	if life := time.Until(cookie.Expires); life < 29*24*time.Hour || life > 30*24*time.Hour {
		t.Fatal("confirmed member lifetime")
	}
	until := cookie.Expires
	call("GET", "devices", "", 200)
	if !cookie.Expires.Equal(until) {
		t.Fatal("device checks must not renew the fixed lifetime")
	}
	call("POST", "presence", "{}", 204)
	call("PUT", "profile", `{"name":"Private","avatar":"invalid"}`, 400)
	call("PUT", "profile", `{"name":"Private","avatar":"sun","role":"admin"}`, 400)
	call("PUT", "profile", `{"name":"Private","avatar":"sun"}`, 204)
	if !strings.Contains(call("GET", "session", "", 200), `"avatar":"sun"`) {
		t.Fatal("profile missing")
	}
	if database == "scribbly" {
		call("PUT", "sync", `{"revision":0,"data":{"scribbly":1,"notes":[]}}`, 400)
		call("PUT", "sync", data, 200)
		call("PUT", "sync", data, 409)
		call("DELETE", "sync", `{"revision":0}`, 409)
		if !strings.Contains(call("GET", "sync", "", 200), sample) {
			t.Fatal("sync round trip")
		}
		call("DELETE", "sync", `{"revision":1}`, 200)
		if !strings.Contains(call("GET", "sync", "", 200), `"data":null`) {
			t.Fatal("deleted copy")
		}
	} else {
		call("GET", "sync", "", 404)
	}

	call("PUT", "data", data, 200)
	call("PUT", "data", data, 409)
	call("POST", "register", strings.Replace(login, "Alice", "bobby", 1), 204)
	call("GET", "data", "", 403)
	call("DELETE", "data", `{"revision":1}`, 403)
	call("GET", "devices", "", 403)
	call("PUT", "profile", `{"name":"Bad","avatar":"sky"}`, 403)
	user = "bobby"
	if !strings.Contains(call("GET", "data", "", 200), `"data":null`) {
		t.Fatal("data leak")
	}
	cookie = alice
	user = "alice"
	change := func(f bson.M) {
		if _, e := app.users.UpdateOne(ctx, bson.M{"_id": user}, bson.M{"$set": f}); e != nil {
			t.Fatal(e)
		}
	}
	change(bson.M{"role": "reader"})
	if database == "scribbly" {
		call("GET", "sync", "", 403)
		call("PUT", "sync", data, 403)
	}
	call("GET", "data", "", 200)
	call("PUT", "data", data, 403)
	call("DELETE", "data", `{"revision":1}`, 403)
	change(bson.M{"role": "admin"})
	call("GET", "data", "", 403)
	call("GET", "stats", "", 200)
	if _, err := app.users.UpdateOne(ctx, bson.M{"_id": user}, bson.M{"$set": bson.M{"role": "unknown"}}); err == nil || knownRole("unknown") {
		t.Fatal("invalid role accepted")
	}
	change(bson.M{"role": "member"})
	call("POST", "logout", "{}", 204)
	cookie = alice
	call("GET", "data", "", 401)
	call("POST", "login", strings.Replace(login, "not", "xyz", 1), 401)
	call("POST", "login", login, 204)
	first := cookie
	call("POST", "login", login, 204)
	second := cookie
	if time.Until(second.Expires) > 12*time.Hour {
		t.Fatal("unconfirmed session persisted too long")
	}
	type sessionView struct {
		ID, Code         string
		Current, Trusted bool
	}
	var other, own []sessionView
	if json.Unmarshal([]byte(call("GET", "devices", "", 200)), &other) != nil || len(other) != 2 || !other[1].Current || other[1].Trusted || len(other[1].Code) != 6 {
		t.Fatal("new session confirmation")
	}
	cookie = first
	if json.Unmarshal([]byte(call("GET", "devices", "", 200)), &own) != nil || own[1].Code != "" || !own[0].Trusted {
		t.Fatal("code must only appear on new device")
	}
	// Exercise the relay through the same HTTPS handlers as the apps.
	publish := func() ([]byte, string) {
		key, err := ecdh.P256().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pub := key.PublicKey().Bytes()
		payload, _ := json.Marshal(map[string]any{"key": pub})
		return pub, string(payload)
	}
	_, keyA := publish()
	pubB, keyB := publish()
	call("PUT", "remote-key", keyA, 204)
	call("PUT", "remote-key", keyA, 204)
	call("PUT", "remote-key", keyB, 409)
	cookie = second
	call("PUT", "remote-key", keyB, 403)
	if strings.Contains(call("GET", "devices", "", 200), "remoteKey") {
		t.Fatal("key returned before confirmation")
	}
	cookie = first
	confirm := `{"id":"` + other[1].ID + `","code":"` + other[1].Code + `"}`
	cookie = second
	call("POST", "verify-device", confirm, 403)
	cookie = first
	call("POST", "verify-device", strings.Replace(confirm, other[1].Code, "invalid", 1), 403)
	call("POST", "verify-device", confirm, 204)
	call("POST", "verify-device", confirm, 403)
	cookie = second

	call("PUT", "remote-key", keyB, 204)
	readInbox := func(index int) *remoteClip {
		t.Helper()
		var rows []struct{ Inbox *remoteClip }
		if json.Unmarshal([]byte(call("GET", "devices", "", 200)), &rows) != nil || len(rows) <= index {
			t.Fatal("bad device list")
		}
		return rows[index].Inbox
	}
	send := func(to string, size, want int) {
		t.Helper()
		packet, _ := json.Marshal(map[string]any{"to": to, "receiverKey": pubB, "nonce": make([]byte, 12), "ciphertext": make([]byte, size)})
		call("POST", "remote-clip", string(packet), want)
	}
	send(other[1].ID, 20, 400)
	cookie = first
	send("unrelated", 20, 403)
	send(other[1].ID, 16, 400)
	send(other[1].ID, maxClipBytes+17, 400)
	call("POST", "remote-clip", `{"text":"plaintext"}`, 400)
	change(bson.M{"role": "reader"})
	send(other[1].ID, 20, 403)
	change(bson.M{"role": "member"})
	send(other[1].ID, 20, 204)
	if readInbox(1) != nil {
		t.Fatal("another session's inbox was returned")
	}
	cookie = second
	received := readInbox(1)
	if received == nil || received.From != own[0].ID || len(received.Ciphertext) != 20 {
		t.Fatal("missing delivery")
	}
	cookie = first
	send(other[1].ID, 25, 204)
	cookie = second
	clearClip := func(id string, want int) { t.Helper(); call("DELETE", "remote-clip", `{"id":"`+id+`"}`, want) }
	clearClip(received.ID, 409)
	next := readInbox(1)
	if next == nil || next.ID == received.ID || len(next.Ciphertext) != 25 {
		t.Fatal("stale dismissal dropped a new delivery")
	}
	clearClip(next.ID, 204)
	if readInbox(1) != nil {
		t.Fatal("dismissed item returned")
	}
	cookie = first
	send(other[1].ID, 20, 204)
	cookie = second
	change(bson.M{"sessions.1.inbox.until": time.Now().Add(-time.Minute)})
	if readInbox(1) != nil {
		t.Fatal("expired clip returned")
	}
	if err := app.expireClips(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := app.users.CountDocuments(ctx, bson.M{"_id": user, "sessions.inbox": bson.M{"$exists": true}}); err != nil || n != 0 {
		t.Fatal("expired envelope retained")
	}
	cookie = first
	send(other[1].ID, 20, 204)
	cookie = second
	change(bson.M{"sessions.0.expires": time.Now().Add(-time.Minute)})
	cookie = first
	call("GET", "data", "", 401)
	cookie = second
	if readInbox(0) != nil {
		t.Fatal("delivery survived expired sender")
	}
	var doc struct {
		Revision int
		Data     json.RawMessage
	}
	if json.Unmarshal([]byte(call("GET", "data", "", 200)), &doc) != nil || doc.Revision != 1 || string(doc.Data) != sample {
		t.Fatal("round trip")
	}
	call("DELETE", "data", `{"revision":1}`, 200)
	call("PUT", "data", data, 409)
	call("POST", "revoke", "{}", 204)
	cookie = second
	call("GET", "data", "", 401)
	call("POST", "login", login, 204)
	call("POST", "erase", `{"password":"wrong"}`, 401)
	previous := cookie
	call("POST", "password", `{"password":"not a real password!","replacement":"different disposable passphrase"}`, 204)
	cookie = previous
	call("GET", "session", "", 401)
	call("POST", "login", strings.Replace(login, "not a real password!", "different disposable passphrase", 1), 204)
	call("POST", "erase", `{"password":"different disposable passphrase"}`, 204)
	call("GET", "session", "", 401)
	call("POST", "login", login, 401)
}
