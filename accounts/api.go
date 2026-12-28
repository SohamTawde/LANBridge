package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/crypto/argon2"
)

type limiter struct {
	mu      sync.Mutex
	until   time.Time
	buckets map[string]int
}

func (l *limiter) allow(key string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); !l.until.After(now) {
		l.buckets = make(map[string]int)
		l.until = now.Add(time.Minute)
	}
	if l.buckets[key] >= max || (l.buckets[key] == 0 && len(l.buckets) >= 8192) {
		return false
	}
	l.buckets[key]++
	return true
}

const cookieName = "__Host-" + database + "-session"

var handle = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{2,31}$")

type credentials struct {
	Device   string `json:"device"`
	Username string `json:"username"`
	Password string `json:"password"`
}
type loginSession struct {
	RemoteKey     []byte      `bson:"remotekey,omitempty"`
	Inbox         *remoteClip `bson:"inbox,omitempty"`
	ID, Label     string
	Created, Seen time.Time
	Trusted       bool
	Digest        []byte
	Expires       time.Time
}
type account struct {
	Google      string `bson:"google,omitempty"`
	GoogleOnly  bool   `bson:"googleonly,omitempty"`
	Photo       string `bson:"photo,omitempty"`
	Username    string `bson:"_id"`
	SyncVersion int64
	SyncData    []byte
	Profile     profile
	Salt, Hash  []byte
	Role        string
	Revision    int64
	Data        []byte
	Sessions    []loginSession
}

func strict(raw []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return utf8.Valid(raw) && dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

func body(w http.ResponseWriter, r *http.Request, n int64, v any) int {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, n))
	if err != nil {
		return 413
	}
	if !strict(b, v) {
		return 400
	}
	return 0
}
func reply(w http.ResponseWriter, v any) int {
	_ = json.NewEncoder(w).Encode(v)
	return 0
}

func passwordKey(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 3, 32*1024, 1, 32)
}
func digest(token string) []byte {
	d := sha256.Sum256([]byte(token))
	return d[:]
}
func sessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	c := http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, Expires: expires}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, &c)
}
func knownRole(role string) bool { return role == "member" || role == "reader" || role == "admin" }

func validPassword(pass string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(pass)) >= 15 && len(pass) <= 256
}

func newSession(label string, existing []loginSession) (string, loginSession) {
	secret := make([]byte, 32)
	rand.Read(secret)
	token := base64.RawURLEncoding.EncodeToString(secret)
	now := time.Now()
	trusted := true
	for _, other := range existing {
		if other.Trusted && other.Expires.After(now) {
			trusted = false
			break
		}
	}
	return token, loginSession{ID: rand.Text(), Label: label, Created: now, Seen: now, Trusted: trusted, Digest: digest(token), Expires: now.Add(12 * time.Hour)}
}
func pushSession(session loginSession) bson.M {
	return bson.M{"$push": bson.M{"sessions": bson.M{"$each": []loginSession{session}, "$slice": -6}}}
}

func (s *service) authenticate(w http.ResponseWriter, r *http.Request, ip string, register bool) int {
	if register && !s.register {
		return 403
	}
	if !s.limits.allow("auth:"+ip, 10) {
		return 429
	}
	var in credentials
	if status := body(w, r, 2048, &in); status != 0 {
		return status
	}
	name := strings.ToLower(in.Username)
	if !handle.MatchString(name) || !validPassword(in.Password) {
		return 400
	}
	if !s.limits.allow("name:"+name, 8) {
		return 429
	}
	select {
	case s.hashes <- struct{}{}:
		defer func() { <-s.hashes }()
	default:
		return 429
	}
	ctx := r.Context()
	salt := make([]byte, 16)
	rand.Read(salt)
	if in.Device == "" {
		in.Device = "Browser"
	}
	if !validLabel(in.Device) {
		return 400
	}
	var token string
	var session loginSession
	if register {
		token, session = newSession(in.Device, nil)
		a := account{Username: name, Role: "member", Salt: salt, Hash: passwordKey(in.Password, salt), Sessions: []loginSession{session}}
		if _, err := s.users.InsertOne(ctx, a); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				return 409
			}
			return 503
		}
	} else {
		var a account
		err := s.users.FindOne(ctx, bson.M{"_id": name}, options.FindOne().SetProjection(bson.M{"hash": 1, "salt": 1, "role": 1, "sessions": 1})).Decode(&a)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return 503
		}
		if len(a.Salt) == 16 {
			salt = a.Salt
		}
		key := passwordKey(in.Password, salt)
		if subtle.ConstantTimeCompare(key, a.Hash) != 1 || !knownRole(a.Role) {
			return 401
		}
		token, session = newSession(in.Device, a.Sessions)
		res, err := s.users.UpdateOne(ctx, bson.M{"_id": name, "hash": a.Hash, "role": a.Role, "googleonly": bson.M{"$ne": true}}, pushSession(session))
		if err != nil {
			return 503
		}
		if res.MatchedCount == 0 {
			return 401
		}
	}
	sessionCookie(w, token, session.Expires)
	return 204
}

func (s *service) api(w http.ResponseWriter, r *http.Request, ip string) int {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	route := r.Method + " " + r.URL.Path
	if strings.HasPrefix(r.URL.Path, "/api/google-") {
		return s.googleAPI(w, r, ip)
	}
	switch route {
	case "POST /api/register", "POST /api/login":
		return s.authenticate(w, r, ip, route == "POST /api/register")
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) != 43 {
		return 401
	}
	d := digest(cookie.Value)
	// Match digest and expiry on the SAME session. MongoDB TTL cleanup is not an authorization check.
	owner := func() bson.M {
		return bson.M{"sessions": bson.M{"$elemMatch": bson.M{"digest": d, "expires": bson.M{"$gt": time.Now()}}}}
	}
	var a account
	fields := bson.M{"role": 1, "revision": 1, "profile": 1, "syncversion": 1}
	if route == "GET /api/session" {
		fields["google"] = 1
		fields["googleonly"] = 1
		fields["photo"] = 1
	}
	if route == "PUT /api/remote-key" || route == "POST /api/remote-clip" || route == "DELETE /api/remote-clip" || route == "GET /api/devices" || route == "POST /api/verify-device" || route == "POST /api/refresh-code" {
		fields["sessions"] = 1
	}
	if route == "POST /api/erase" || route == "POST /api/password" || route == "POST /api/confirm-pair" {
		fields["hash"] = 1
		fields["salt"] = 1
	}
	err = s.users.FindOne(ctx, owner(), options.FindOne().SetProjection(fields)).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 401
	}
	if err != nil {
		return 503
	}
	if !knownRole(a.Role) {
		return 403
	}
	if route == "GET /api/session" {
		return reply(w, map[string]any{"username": a.Username, "role": a.Role, "revision": a.Revision, "profile": a.Profile, "syncVersion": a.SyncVersion, "googleLinked": a.Google != "", "googleOnly": a.GoogleOnly, "photo": a.Photo})
	}
	// Bind UI operations to the displayed account even if another tab changes the cookie.
	if r.Header.Get("X-Account") != a.Username {
		return 403
	}
	filter := owner()
	filter["_id"] = a.Username
	filter["role"] = a.Role
	switch route {
	case "PUT /api/remote-key", "POST /api/remote-clip", "DELETE /api/remote-clip":
		return s.remote(w, r, filter, a, d)
	case "PUT /api/sync", "GET /api/sync", "DELETE /api/sync":
		if database != "scribbly" {
			return 404
		}
		if a.Role != "member" {
			return 403
		}
		if r.Method == "GET" {
			var doc account
			err := s.users.FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"syncdata": 1, "syncversion": 1})).Decode(&doc)
			if errors.Is(err, mongo.ErrNoDocuments) {
				return 401
			}
			if err != nil {
				return 503
			}
			return reply(w, map[string]any{"revision": doc.SyncVersion, "data": json.RawMessage(doc.SyncData)})
		}
		var payload struct {
			Revision *int64
			Data     json.RawMessage
		}
		if st := body(w, r, 5<<20, &payload); st != 0 {
			return st
		}
		if payload.Revision == nil || *payload.Revision < 0 {
			return 400
		}
		var sealed []byte
		if r.Method == "PUT" {
			sealed = validated(payload.Data)
			if sealed == nil {
				return 400
			}
		} else if payload.Data != nil {
			return 400
		}
		filter = owner()
		filter["_id"], filter["role"] = a.Username, "member"
		filter["syncversion"] = *payload.Revision
		if *payload.Revision == 0 {
			filter["syncversion"] = bson.M{"$in": bson.A{nil, 0}}
		}
		res, e := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"syncdata": sealed}, "$inc": bson.M{"syncversion": 1}})
		if e != nil {
			return 503
		}
		if res.MatchedCount != 1 {
			return 409
		}
		return reply(w, map[string]int64{"revision": *payload.Revision + 1})
	case "POST /api/refresh-code", "GET /api/devices", "POST /api/presence", "POST /api/verify-device", "POST /api/remove-device", "PUT /api/profile":
		return s.manage(w, r, filter, a, d)
	case "POST /api/logout", "POST /api/revoke":
		update := bson.M{"$pull": bson.M{"sessions": bson.M{"digest": d}}}
		if route == "POST /api/revoke" {
			update = bson.M{"$set": bson.M{"sessions": bson.A{}}}
		}
		if _, err := s.users.UpdateOne(ctx, filter, update); err != nil {
			return 503
		}
		sessionCookie(w, "", time.Time{})
		return 204
	case "POST /api/erase", "POST /api/password", "POST /api/confirm-pair":
		if !s.limits.allow("reauth:"+a.Username, 4) {
			return 429
		}
		var in struct{ Password, Replacement, DeviceCode string }
		if st := body(w, r, 2048, &in); st != 0 {
			return st
		}
		select {
		case s.hashes <- struct{}{}:
			defer func() { <-s.hashes }()
		default:
			return 429
		}
		if subtle.ConstantTimeCompare(passwordKey(in.Password, a.Salt), a.Hash) != 1 {
			return 401
		}
		filter = owner()
		filter["_id"], filter["hash"], filter["role"] = a.Username, a.Hash, a.Role
		if route == "POST /api/confirm-pair" {
			return s.confirmPair(r, filter, in.DeviceCode)
		}
		if route == "POST /api/password" {
			if !validPassword(in.Replacement) || in.Replacement == in.Password {
				return 400
			}
			salt := make([]byte, 16)
			rand.Read(salt)
			update := bson.M{"salt": salt, "hash": passwordKey(in.Replacement, salt), "sessions": bson.A{}}
			res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": update})
			if err != nil {
				return 503
			}
			if res.MatchedCount == 0 {
				return 409
			}
			sessionCookie(w, "", time.Time{})
			return 204
		}
		if in.Replacement != "" {
			return 400
		}
		res, err := s.users.DeleteOne(ctx, filter)
		if err != nil {
			return 503
		}
		if res.DeletedCount == 0 {
			return 409
		}
		sessionCookie(w, "", time.Time{})
		return 204
	case "GET /api/stats":
		if a.Role != "admin" {
			return 403
		}
		count, err := s.users.CountDocuments(ctx, bson.M{})
		if err != nil {
			return 503
		}
		return reply(w, map[string]int64{"accounts": count})
	case "GET /api/data":
		if a.Role != "member" && a.Role != "reader" {
			return 403
		}
		var row account
		err := s.users.FindOne(ctx, filter, options.FindOne().SetProjection(bson.M{"data": 1, "revision": 1})).Decode(&row)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 401
		}
		if err != nil {
			return 503
		}
		return reply(w, map[string]any{"revision": row.Revision, "data": json.RawMessage(row.Data)})
	case "PUT /api/data", "DELETE /api/data":
		if a.Role != "member" {
			return 403
		}
		var in struct {
			Revision *int64
			Data     json.RawMessage
		}
		if st := body(w, r, bodyLimit, &in); st != 0 {
			return st
		}
		if in.Revision == nil || *in.Revision < 0 {
			return 400
		}
		var data []byte
		if r.Method == "PUT" {
			data = validated(in.Data)
			if data == nil {
				return 400
			}
		} else if in.Data != nil {
			return 400
		}
		filter = owner()
		filter["_id"] = a.Username
		filter["role"] = "member"
		filter["revision"] = *in.Revision
		res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"data": data}, "$inc": bson.M{"revision": 1}})
		if err != nil {
			return 503
		}
		if res.MatchedCount == 0 {
			return 409
		}
		return reply(w, map[string]int64{"revision": *in.Revision + 1})
	default:
		return 404
	}
}
