package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestConfigPersistence(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.TCPPort != 47890 || c.WebPort != 47891 || c.AutoAcceptMaxMB != 50 || c.AllowNonPrivateSubnets {
		t.Fatal(c)
	}
	c.DeviceName = "desk"
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || got != c {
		t.Fatal(got, err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(dir); err == nil {
		t.Fatal("accepted corrupt config")
	}
}

func TestPeers(t *testing.T) {
	dir := t.TempDir()
	p := TrustedPeer{"device", "laptop", bytes.Repeat([]byte{3}, 32), time.Now().UTC()}
	if err := SavePeers(dir, []TrustedPeer{p}); err != nil {
		t.Fatal(err)
	}
	if err := SavePeers(dir, []TrustedPeer{p, p}); err == nil {
		t.Fatal("accepted duplicate identity")
	}
	got, err := LoadPeers(dir)
	if err != nil || !reflect.DeepEqual(got, []TrustedPeer{p}) {
		t.Fatal(got, err)
	}
}
