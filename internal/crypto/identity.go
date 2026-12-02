// Package crypto manages LANBridge's persistent desktop identity.
package crypto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/soham/lanbridge/internal/config"
)

type Identity struct {
	cert tls.Certificate
	ID   string
}

func DeviceID(key ed25519.PublicKey) string {
	hash := sha256.Sum256(key)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(hash[:16])
}
func (id *Identity) PublicKey() ed25519.PublicKey {
	return bytes.Clone(id.cert.Leaf.PublicKey.(ed25519.PublicKey))
}

func Load(dir string) (*Identity, error) {
	path := filepath.Join(dir, "identity.key")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := create(dir, path); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(data, data)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	pub, ok := leaf.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("identity must use Ed25519")
	}
	cert.Leaf = leaf
	return &Identity{cert, DeviceID(pub)}, nil
}

func create(dir, path string) error {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: DeviceID(pub)}, NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		return err
	}
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".identity-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	data := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// Publish a complete identity without replacing another first boot's key.
	return os.Link(f.Name(), path)
}

const PairProtocol = "lanbridge-pair/1"
const SessionProtocol = "lanbridge/1"

func (id *Identity) tlsConfig(proto string, verify func(ed25519.PublicKey) error) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{id.cert}, ClientAuth: tls.RequireAnyClientCert, NextProtos: []string{proto}, SessionTicketsDisabled: true,
		// LANBridge authenticates public-key pins instead of DNS names and public CAs.
		InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
			if s.NegotiatedProtocol != proto || len(s.PeerCertificates) != 1 {
				return errors.New("unexpected protocol or certificate chain")
			}
			leaf := s.PeerCertificates[0]
			pub, ok := leaf.PublicKey.(ed25519.PublicKey)
			if !ok || time.Now().Before(leaf.NotBefore) || time.Now().After(leaf.NotAfter) || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
				return errors.New("invalid Ed25519 device certificate")
			}
			if bytes.Equal(pub, id.PublicKey()) {
				return errors.New("refusing own identity")
			}
			return verify(pub)
		}}
}

// PairTLS is exclusively for interactive pairing on an explicitly opened connection.
func (id *Identity) PairTLS() *tls.Config {
	return id.tlsConfig(PairProtocol, func(ed25519.PublicKey) error { return nil })
}
func (id *Identity) TrustedTLS(dir, expectedID string) *tls.Config {
	return id.tlsConfig(SessionProtocol, func(pub ed25519.PublicKey) error {
		fingerprint := DeviceID(pub)
		if expectedID != "" && expectedID != fingerprint {
			return errors.New("unexpected peer identity")
		}
		peers, err := config.LoadPeers(dir)
		if err != nil {
			return err
		}
		for _, p := range peers {
			if p.DeviceID == fingerprint && bytes.Equal(p.PublicKey, pub) {
				return nil
			}
		}
		return errors.New("untrusted peer")
	})
}
