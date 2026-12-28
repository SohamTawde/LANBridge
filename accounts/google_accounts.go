package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func (s *service) googleAPI(w http.ResponseWriter, r *http.Request, ip string) int {
	g := s.google
	if r.URL.Path == "/api/google-config" && r.Method == "GET" {
		return reply(w, map[string]bool{"enabled": g != nil})
	}
	if g == nil || r.Method != "POST" {
		return 404
	}
	var in googleRequest
	if st := body(w, r, 24<<10, &in); st != 0 {
		return st
	}
	switch r.URL.Path {
	case "/api/google-start", "/api/google-unlink":
		if !s.limits.allow("google:"+ip, 12) {
			return 429
		}
		if r.URL.Path == "/api/google-start" && in.Action == "login" {
			return s.startGoogle(w, r, in, "", "")
		}
		owner := r.Header.Get("X-Account")
		c, err := r.Cookie(cookieName)
		if err != nil || len(c.Value) != 43 || !handle.MatchString(owner) {
			return 401
		}
		session := string(digest(c.Value))
		filter := googleOwner(owner, session)
		var a account
		err = s.users.FindOne(r.Context(), filter, options.FindOne().SetProjection(bson.M{"role": 1, "hash": 1, "salt": 1, "google": 1, "googleonly": 1})).Decode(&a)
		if err != nil || !knownRole(a.Role) {
			return 401
		}
		if r.URL.Path == "/api/google-unlink" || in.Action == "link" {
			if a.GoogleOnly || !validPassword(in.Password) {
				return 401
			}
			if !s.limits.allow("reauth:"+owner, 4) {
				return 429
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
			if r.URL.Path == "/api/google-unlink" {
				if a.Google == "" {
					return 409
				}
				filter["google"], filter["hash"] = a.Google, a.Hash
				// End sessions obtained through the old identity as well as this session.
				return s.googleUpdate(w, r, filter, bson.M{"$unset": bson.M{"google": 1, "photo": 1}, "$set": bson.M{"sessions": bson.A{}, "profile.avatar": "ink"}}, true)
			}
			if a.Google != "" {
				return 409
			}
		} else if in.Action == "confirm" {
			if a.Google == "" {
				return 403
			}
		} else if (in.Action != "erase" && in.Action != "password") || !a.GoogleOnly || a.Google == "" {
			return 403
		}
		return s.startGoogle(w, r, in, owner, session)
	case "/api/google-finish", "/api/google-enroll":
		enroll := r.URL.Path == "/api/google-enroll"
		g.mu.Lock()
		a, ok := g.pending[in.Ticket]
		if !ok || !a.expiry.After(time.Now()) || enroll != (a.enrollment != nil) ||
			(a.platform == "web" && webTicket(r) != in.Ticket) {
			g.mu.Unlock()
			return 401
		}
		if a.owner != "" {
			c, err := r.Cookie(cookieName)
			if err != nil || r.Header.Get("X-Account") != a.owner || string(digest(c.Value)) != a.session {
				g.mu.Unlock()
				return 403
			}
		}
		if !enroll && a.platform == "web" && a.code == "" {
			g.mu.Unlock()
			return reply(w, map[string]bool{"pending": true})
		}
		delete(g.pending, in.Ticket)
		g.mu.Unlock()
		if enroll {
			if !s.register || a.action != "login" {
				return 403
			}
			return s.enrollGoogle(w, r.Context(), strings.ToLower(in.Username), a.device, *a.enrollment)
		}
		if a.platform == "desktop" {
			a.code = in.Code
		}
		if a.platform != "android" && (a.code == "" || a.code == "!cancel") {
			return 401
		}
		identity, err := g.verify(r.Context(), a, in.Token)
		if err != nil || identity.Subject == "" {
			return 401
		}
		if a.action == "login" {
			return s.googleLogin(w, r, a, identity)
		}
		filter := googleOwner(a.owner, a.session)
		if a.action == "link" {
			filter["google"] = bson.M{"$exists": false}
			fields := bson.M{"google": identity.Subject}
			if identity.Photo != "" {
				fields["photo"] = identity.Photo
				fields["profile.avatar"] = "google"
			}
			return s.googleUpdate(w, r, filter, bson.M{"$set": fields}, false)
		}
		if a.action == "confirm" {
			filter["google"] = identity.Subject
			return s.confirmPair(r, filter, in.DeviceCode)
		}
		filter["google"], filter["googleonly"] = identity.Subject, true
		if a.action == "password" {
			if !validPassword(in.Replacement) {
				return 400
			}
			select {
			case s.hashes <- struct{}{}:
				defer func() { <-s.hashes }()
			default:
				return 429
			}
			salt := make([]byte, 16)
			rand.Read(salt)
			return s.googleUpdate(w, r, filter, bson.M{"$set": bson.M{"salt": salt, "hash": passwordKey(in.Replacement, salt), "googleonly": false, "sessions": bson.A{}}}, true)
		}
		if a.action != "erase" {
			return 403
		}
		res, err := s.users.DeleteOne(r.Context(), filter)
		if err != nil {
			return 503
		}
		if res.DeletedCount != 1 {
			return 403
		}
		sessionCookie(w, "", time.Time{})
		return 204
	}
	return 404
}

func googleOwner(name, session string) bson.M {
	return bson.M{"_id": name, "role": bson.M{"$in": bson.A{"member", "reader", "admin"}}, "sessions": bson.M{"$elemMatch": bson.M{"digest": []byte(session), "expires": bson.M{"$gt": time.Now()}}}}
}
func (s *service) googleUpdate(w http.ResponseWriter, r *http.Request, filter, update bson.M, logout bool) int {
	res, err := s.users.UpdateOne(r.Context(), filter, update)
	if mongo.IsDuplicateKeyError(err) {
		return 409
	}
	if err != nil {
		return 503
	}
	if res.MatchedCount != 1 {
		return 403
	}
	if logout {
		sessionCookie(w, "", time.Time{})
	}
	return 204
}

// A Google subject is unique within the single, verified issuer. Never match
// an existing account by its email, chosen username or display name.
func (s *service) googleLogin(w http.ResponseWriter, r *http.Request, a googleAttempt, id googleIdentity) int {
	var user account
	err := s.users.FindOne(r.Context(), bson.M{"google": id.Subject}, options.FindOne().SetProjection(bson.M{"role": 1, "sessions": 1})).Decode(&user)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if !s.register {
			return 403
		}
		// No automatic account creation. The person can instead sign in locally
		// and link the identity from Security & privacy.
		t := s.google.save(googleAttempt{enrollment: &id, platform: a.platform, device: a.device, action: "login", expiry: time.Now().Add(2 * time.Minute)})
		if t == "" {
			return 429
		}
		if a.platform == "web" {
			http.SetCookie(w, &http.Cookie{Name: googleCookie, Value: t, Secure: true, HttpOnly: true, Path: "/", SameSite: http.SameSiteLaxMode, MaxAge: 120})
		}
		return reply(w, map[string]string{"enroll": t, "name": id.Name})
	}
	if err != nil {
		return 503
	}
	if !knownRole(user.Role) {
		return 403
	}
	token, session := newSession(a.device, user.Sessions)
	update := pushSession(session)
	if id.Photo != "" {
		update["$set"] = bson.M{"photo": id.Photo}
	}
	st := s.googleUpdate(w, r, bson.M{"_id": user.Username, "role": user.Role, "google": id.Subject}, update, false)
	if st == 204 {
		sessionCookie(w, token, session.Expires)
	}
	return st
}
func (s *service) enrollGoogle(w http.ResponseWriter, ctx context.Context, name, device string, id googleIdentity) int {
	if !handle.MatchString(name) {
		return 400
	}
	token, session := newSession(device, nil)
	p := profile{Name: id.Name, Avatar: "ink"}
	if p.Name == "" {
		p.Name = name
	}
	if id.Photo != "" {
		p.Avatar = "google"
	}
	// An empty binary hash cannot match an Argon2 password. Password sign-in
	// remains explicitly disabled until a fresh Google confirmation sets one.
	salt := make([]byte, 16)
	rand.Read(salt)
	a := account{Username: name, Google: id.Subject, GoogleOnly: true, Photo: id.Photo, Profile: p, Salt: salt, Hash: []byte{}, Role: "member", Sessions: []loginSession{session}}
	_, err := s.users.InsertOne(ctx, a)
	if mongo.IsDuplicateKeyError(err) {
		return 409
	}
	if err != nil {
		return 503
	}
	sessionCookie(w, token, session.Expires)
	return 204
}
