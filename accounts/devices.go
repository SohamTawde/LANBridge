package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type profile struct {
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}

func validLabel(name string) bool {
	if name == "" || strings.TrimSpace(name) != name || len([]rune(name)) > 48 {
		return false
	}
	for _, c := range name {
		if !unicode.IsPrint(c) {
			return false
		}
	}
	return true
}

func codeFor(id []byte) string {
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(id[:4])%1000000)
}

func (s *service) manage(w http.ResponseWriter, r *http.Request, filter bson.M, a account, d []byte) int {
	ctx := r.Context()
	now := time.Now()
	switch r.Method + " " + r.URL.Path {
	case "POST /api/refresh-code":
		if !s.limits.allow("new-code:"+a.Username, 5) {
			return 429
		}
		for _, old := range a.Sessions {
			if !bytes.Equal(old.Digest, d) || old.Trusted || !old.Expires.After(now) {
				continue
			}
			token, next := newSession(old.Label, nil)
			next.Trusted = false
			next.Expires = old.Expires
			filter["sessions"].(bson.M)["$elemMatch"].(bson.M)["trusted"] = false
			res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"sessions.$": next}})
			if err != nil {
				return 503
			}
			if res.ModifiedCount != 1 {
				return 409
			}
			sessionCookie(w, token, next.Expires)
			return 204
		}
		return 403
	case "GET /api/devices":
		var list []map[string]any
		canReceive := false
		for _, v := range a.Sessions {
			if bytes.Equal(v.Digest, d) && v.Trusted && a.Role == "member" && v.Expires.After(now) {
				canReceive = true
				break
			}
		}
		for _, device := range a.Sessions {
			if !device.Expires.After(now) {
				continue
			}
			current := string(device.Digest) == string(d)
			// Fixed lifetime, not a sliding renewal. Keep unconfirmed sessions
			// and administrative access at their original short lifetime.
			if current && device.Trusted && a.Role == "member" && !device.Created.IsZero() {
				until := device.Created.Add(30 * 24 * time.Hour)
				if device.Expires.Before(until) {
					filter["sessions"].(bson.M)["$elemMatch"].(bson.M)["trusted"] = true
					res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"sessions.$.expires": until}})
					if err != nil {
						return 503
					}
					if res.MatchedCount != 1 {
						return 401
					}
					cookie, err := r.Cookie(cookieName)
					if err != nil {
						return 401
					}
					sessionCookie(w, cookie.Value, until)
					device.Expires = until
				}
			}
			out := map[string]any{"label": device.Label, "id": device.ID, "current": current, "trusted": device.Trusted, "created": device.Created, "expires": device.Expires, "active": device.Seen.After(now.Add(-90 * time.Second))}
			if current && !device.Trusted && now.Before(device.Created.Add(10*time.Minute)) {
				out["code"] = codeFor(d)
			}
			if canReceive {
				addRemoteFields(out, a, device, current, now)
			}
			list = append(list, out)
		}
		return reply(w, list)
	case "POST /api/presence":
		_, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"sessions.$.seen": now}})
		if err != nil {
			return 503
		}
		return 204
	case "PUT /api/profile":
		var p profile
		if st := body(w, r, 512, &p); st != 0 {
			return st
		}
		if !validLabel(p.Name) {
			return 400
		}
		switch p.Avatar {
		case "google":
			filter["photo"] = bson.M{"$exists": true}
		case "ink", "sun", "leaf", "sky", "rose", "plum":
		default:
			return 400
		}
		res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"profile": p}})
		if err != nil {
			return 503
		}
		if res.MatchedCount == 0 {
			return 401
		}
		return 204
	case "POST /api/remove-device", "POST /api/verify-device":
		var input struct{ ID, Code string }
		if st := body(w, r, 512, &input); st != 0 {
			return st
		}
		if input.ID == "" {
			return 400
		}
		if r.URL.Path == "/api/remove-device" {
			res, err := s.users.UpdateOne(ctx, filter, bson.M{"$pull": bson.M{"sessions": bson.M{"id": input.ID}}})
			if err != nil {
				return 503
			}
			if res.ModifiedCount != 1 {
				return 404
			}
			return 204
		}
		// Cross-device confirmation needs the numeric code shown in the other session.
		// Confirmation never grants file or clipboard access.
		if !s.limits.allow("verify:"+a.Username, 5) {
			return 429
		}
		var currentTrusted bool
		var target loginSession
		for _, device := range a.Sessions {
			if device.ID == input.ID {
				target = device
			}
			if string(device.Digest) == string(d) {
				currentTrusted = device.Trusted
			}
		}
		if !currentTrusted || target.ID == "" || target.Trusted || !target.Expires.After(now) || target.Created.Before(now.Add(-10*time.Minute)) || codeFor(target.Digest) != input.Code {
			return 403
		}
		filter["sessions"].(bson.M)["$elemMatch"].(bson.M)["trusted"] = true
		res, err := s.users.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"sessions.$[device].trusted": true}}, options.UpdateOne().SetArrayFilters([]any{bson.M{"device.id": input.ID}}))
		if err != nil {
			return 503
		}
		if res.ModifiedCount != 1 {
			return 409
		}
		return 204
	}
	return 404
}

// A second unconfirmed session cannot vouch for the first by itself. Require
// a fresh proof for the same account and the other device's live code, then
// confirm both sessions in one write. Never infer identity from device names.
func (s *service) confirmPair(r *http.Request, filter bson.M, code string) int {
	name := r.Header.Get("X-Account")
	if !s.limits.allow("verify:"+name, 5) {
		return 429
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(code) != 6 {
		return 403
	}
	var a account
	if err = s.users.FindOne(r.Context(), filter, options.FindOne().SetProjection(bson.M{"sessions": 1})).Decode(&a); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 403
		}
		return 503
	}
	now := time.Now()
	var current, target string
	for _, device := range a.Sessions {
		if len(device.Digest) < 4 || !device.Expires.After(now) {
			continue
		}
		if bytes.Equal(digest(cookie.Value), device.Digest) {
			current = device.ID
			if codeFor(device.Digest) == code {
				return 403
			}
			continue
		}
		if !device.Trusted && now.Before(device.Created.Add(10*time.Minute)) && codeFor(device.Digest) == code {
			if target != "" {
				return 403
			}
			target = device.ID
		}
	}
	if current == "" || target == "" {
		return 403
	}
	filter["$and"] = bson.A{bson.M{"sessions": bson.M{"$elemMatch": bson.M{"id": target, "trusted": false, "expires": bson.M{"$gt": now}, "created": bson.M{"$gt": now.Add(-10 * time.Minute)}}}}}
	res, err := s.users.UpdateOne(r.Context(), filter, bson.M{"$set": bson.M{"sessions.$[device].trusted": true}}, options.UpdateOne().SetArrayFilters([]any{bson.M{"device.id": bson.M{"$in": bson.A{target, current}}}}))
	if err != nil {
		return 503
	}
	if res.ModifiedCount != 1 {
		return 403
	}
	return 204
}
