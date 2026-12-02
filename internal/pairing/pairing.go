package pairing

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/soham/lanbridge/internal/config"
	identity "github.com/soham/lanbridge/internal/crypto"
	"github.com/soham/lanbridge/internal/protocol"
	"golang.org/x/crypto/hkdf"
)

type offer struct {
	ID         string `json:"device_id"`
	Name       string `json:"name"`
	Key        []byte `json:"ed25519_pub_b64"`
	Commitment []byte `json:"commitment"`
}
type reveal struct {
	Ephemeral []byte `json:"ephemeral_x25519_b64"`
}
type decision struct {
	Accepted bool `json:"accepted"`
}

func exchange(c *tls.Conn, first bool, kind protocol.MessageType, out, in any) error {
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	send := func() error { return protocol.WriteFrame(c, protocol.Frame{Type: kind, Payload: data}) }
	read := func() error {
		f, err := protocol.ReadFrame(c)
		if err != nil {
			return err
		}
		if f.Type != kind || f.Flags != 0 || len(f.Payload) > 2048 {
			return errors.New("invalid pairing frame")
		}
		return json.Unmarshal(f.Payload, in)
	}
	if first {
		if err := send(); err != nil {
			return err
		}
		return read()
	}
	if err := read(); err != nil {
		return err
	}
	return send()
}

var trustMu sync.Mutex

func remember(dir string, p config.TrustedPeer) error {
	trustMu.Lock()
	defer trustMu.Unlock()
	peers, err := config.LoadPeers(dir)
	if err != nil {
		return err
	}
	for _, old := range peers {
		if old.DeviceID == p.DeviceID {
			if !bytes.Equal(old.PublicKey, p.PublicKey) {
				return errors.New("peer identity conflict")
			}
			return nil
		}
	}
	return config.SavePeers(dir, append(peers, p))
}

// Pair owns the connection. confirm must honor its context and obtain the user's decision.
func Pair(ctx context.Context, c *tls.Conn, initiator bool, id *identity.Identity, dir, name string, confirm func(context.Context, config.TrustedPeer, string) bool) (config.TrustedPeer, error) {
	var peer config.TrustedPeer
	defer c.Close()
	if confirm == nil || name == "" || len(name) > 250 {
		return peer, errors.New("pairing needs a device name and confirmation")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := c.SetDeadline(deadline); err != nil {
		return peer, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.HandshakeContext(ctx); err != nil {
		return peer, err
	}
	state := c.ConnectionState()
	if state.NegotiatedProtocol != identity.PairProtocol || len(state.PeerCertificates) != 1 {
		return peer, errors.New("pairing TLS required")
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return peer, err
	}
	ephemeral := key.PublicKey().Bytes()
	commit := sha256.Sum256(ephemeral)
	var remote offer
	if err = exchange(c, initiator, protocol.MsgPairReq, offer{id.ID, name, id.PublicKey(), commit[:]}, &remote); err != nil {
		return peer, err
	}
	pub, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || !bytes.Equal(pub, remote.Key) || identity.DeviceID(pub) != remote.ID || remote.Name == "" || len(remote.Name) > 250 || len(remote.Commitment) != 32 {
		return peer, errors.New("invalid pairing identity")
	}
	var opening reveal
	if err = exchange(c, initiator, protocol.MsgPairAck, reveal{ephemeral}, &opening); err != nil {
		return peer, err
	}
	check := sha256.Sum256(opening.Ephemeral)
	if !bytes.Equal(check[:], remote.Commitment) {
		return peer, errors.New("pairing commitment mismatch")
	}
	remoteKey, err := ecdh.X25519().NewPublicKey(opening.Ephemeral)
	if err != nil {
		return peer, err
	}
	secret, err := key.ECDH(remoteKey)
	if err != nil {
		return peer, err
	}
	first, second := id.PublicKey(), pub
	if !initiator {
		first, second = second, first
	}
	var code [4]byte
	if _, err = io.ReadFull(hkdf.New(sha256.New, secret, append(bytes.Clone(first), second...), []byte("lanbridge-sas-v1")), code[:]); err != nil {
		return peer, err
	}
	peer = config.TrustedPeer{DeviceID: remote.ID, DisplayName: remote.Name, PublicKey: pub, PairedAt: time.Now().UTC()}
	accepted := confirm(ctx, peer, fmt.Sprintf("%06d", binary.BigEndian.Uint32(code[:])%1000000))
	var other decision
	if err = exchange(c, initiator, protocol.MsgPairAck, decision{accepted}, &other); err != nil {
		return peer, err
	}
	if !accepted || !other.Accepted {
		return peer, errors.New("pairing declined")
	}
	return peer, remember(dir, peer)
}

// Tokens stores digests of outstanding single-use browser invitations.
type Tokens struct {
	mu      sync.Mutex
	expires map[[32]byte]time.Time
}

func (t *Tokens) Issue() (string, error) {
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if t.expires == nil {
		t.expires = make(map[[32]byte]time.Time)
	}
	for k, expiry := range t.expires {
		if !expiry.After(now) {
			delete(t.expires, k)
		}
	}
	t.expires[sha256.Sum256(token[:])] = now.Add(120 * time.Second)
	return hex.EncodeToString(token[:]), nil
}
func (t *Tokens) Consume(s string) bool {
	if len(s) != 64 {
		return false
	}
	token, err := hex.DecodeString(s)
	if err != nil {
		return false
	}
	k := sha256.Sum256(token)
	t.mu.Lock()
	defer t.mu.Unlock()
	expiry := t.expires[k]
	delete(t.expires, k)
	return time.Now().Before(expiry)
}
