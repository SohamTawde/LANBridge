package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"log"
	"net/http"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Remote Bridge has a single, short-lived inbox per confirmed session. It
// never reads LAN clipboard history or grants access to a local pairing.
const clipLifetime = 10 * time.Minute
const maxClipBytes = 16 * 1024

type remoteClip struct {
	ID         string    `json:"id"`
	From       string    `json:"from"`
	Nonce      []byte    `json:"nonce"`
	Ciphertext []byte    `json:"ciphertext"`
	Until      time.Time `json:"until"`
}

func remotePeer(a account, id string, now time.Time) *loginSession {
	for i := range a.Sessions {
		peer := &a.Sessions[i]
		if peer.ID == id && peer.Trusted && peer.Expires.After(now) && len(peer.RemoteKey) == 65 {
			return peer
		}
	}
	return nil
}

// Only the addressed session gets the envelope. Never return another
// device's ciphertext or a key list to an unconfirmed session.
func addRemoteFields(out map[string]any, a account, device loginSession, current bool, now time.Time) {
	if remotePeer(a, device.ID, now) == nil {
		return
	}
	out["remoteKey"] = device.RemoteKey
	clip := device.Inbox
	if current && clip != nil && clip.Until.After(now) && remotePeer(a, clip.From, now) != nil {
		out["inbox"] = clip
	}
}

func (s *service) remote(w http.ResponseWriter, r *http.Request, filter bson.M, a account, digest []byte) int {
	now := time.Now()
	var me loginSession
	for _, v := range a.Sessions {
		if bytes.Equal(v.Digest, digest) {
			me = v
			break
		}
	}
	if a.Role != "member" || !me.Trusted || me.ID == "" || !me.Expires.After(now) {
		return 403
	}
	if !s.limits.allow("remote:"+a.Username, 30) {
		return 429
	}
	match := filter["sessions"].(bson.M)["$elemMatch"].(bson.M)
	match["trusted"] = true
	match["id"] = me.ID
	// Enforce session validity again in the write, including the destination.
	var update bson.M
	opts := options.UpdateOne()
	switch r.Method + " " + r.URL.Path {
	case "PUT /api/remote-key":
		var in struct{ Key []byte }
		if st := body(w, r, 256, &in); st != 0 {
			return st
		}
		if _, err := ecdh.P256().NewPublicKey(in.Key); err != nil {
			return 400
		}
		if len(me.RemoteKey) > 0 {
			if bytes.Equal(me.RemoteKey, in.Key) {
				return 204
			}
			return 409
		}
		match["remotekey"] = bson.M{"$exists": false}
		update = bson.M{"$set": bson.M{"sessions.$.remotekey": in.Key}}
	case "POST /api/remote-clip":
		var in struct {
			To                             string
			ReceiverKey, Nonce, Ciphertext []byte
		}
		if st := body(w, r, 24<<10, &in); st != 0 {
			return st
		}
		if in.To == me.ID || in.To == "" || len(in.Nonce) != 12 || len(in.Ciphertext) <= 16 || len(in.Ciphertext) > maxClipBytes+16 {
			return 400
		}
		peer := remotePeer(a, in.To, now)
		if len(me.RemoteKey) != 65 || peer == nil || !bytes.Equal(in.ReceiverKey, peer.RemoteKey) {
			return 403
		}
		match["remotekey"] = me.RemoteKey
		target := bson.M{"id": in.To, "trusted": true, "expires": bson.M{"$gt": now}, "remotekey": peer.RemoteKey}
		filter["$and"] = bson.A{bson.M{"sessions": bson.M{"$elemMatch": target}}}
		opts.SetArrayFilters([]any{bson.M{"peer.id": in.To}})
		clip := remoteClip{ID: rand.Text(), From: me.ID, Nonce: in.Nonce, Ciphertext: in.Ciphertext, Until: now.Add(clipLifetime)}
		update = bson.M{"$set": bson.M{"sessions.$[peer].inbox": clip}}
	case "DELETE /api/remote-clip":
		var in struct{ ID string }
		if st := body(w, r, 128, &in); st != 0 {
			return st
		}
		if in.ID == "" {
			return 400
		}
		// A delayed dismissal must not erase a more recent delivery.
		match["inbox.id"] = in.ID
		update = bson.M{"$unset": bson.M{"sessions.$.inbox": ""}}
	default:
		return 404
	}
	res, err := s.users.UpdateOne(r.Context(), filter, update, opts)
	if err != nil {
		return 503
	}
	if res.MatchedCount != 1 {
		return 409
	}
	return 204
}

// A TTL index on a nested timestamp would delete the whole account.
// Limit removal to the expired inbox, independently of the read-time check.
func (s *service) expireClips(ctx context.Context, now time.Time) error {
	cutoff := bson.M{"$lte": now}
	_, err := s.users.UpdateMany(ctx, bson.M{"sessions.inbox.until": cutoff},
		bson.M{"$unset": bson.M{"sessions.$[expired].inbox": ""}},
		options.UpdateMany().SetArrayFilters([]any{bson.M{"expired.inbox.until": cutoff}}))
	return err
}
func (s *service) cleanRemoteClips(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		run, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := s.expireClips(run, time.Now()); err != nil && ctx.Err() == nil {
			log.Print("Remote clipboard cleanup failed")
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
