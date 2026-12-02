package config

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Config struct {
	DeviceName             string `json:"device_name"`
	TCPPort                uint16 `json:"tcp_port"`
	WebPort                uint16 `json:"web_port"`
	DownloadDir            string `json:"download_dir"`
	AutoAcceptMaxMB        int    `json:"auto_accept_max_mb"`
	ClipboardSyncEnabled   bool   `json:"clipboard_sync_enabled"`
	SyncImages             bool   `json:"sync_images"`
	MaxClipboardImageMB    int    `json:"max_clipboard_image_mb"`
	AllowNonPrivateSubnets bool   `json:"allow_non_private_subnets"`
}

func Dir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	name := "lanbridge"
	if runtime.GOOS == "windows" {
		name = "LANBridge"
	}
	return filepath.Join(root, name), nil
}

func Load(dir string) (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, err
	}
	host, err := os.Hostname()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{DeviceName: host, TCPPort: 47890, WebPort: 47891, DownloadDir: filepath.Join(home, "Downloads", "LANBridge"), AutoAcceptMaxMB: 50, ClipboardSyncEnabled: true, SyncImages: true, MaxClipboardImageMB: 10}
	path := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, Save(dir, cfg)
	}
	if err != nil {
		return Config{}, err
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("config.json: %w", err)
	}
	if strings.HasPrefix(cfg.DownloadDir, "~/") {
		cfg.DownloadDir = filepath.Join(home, cfg.DownloadDir[2:])
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	if strings.TrimSpace(c.DeviceName) == "" || c.TCPPort == 0 || c.WebPort == 0 || c.TCPPort == c.WebPort || !filepath.IsAbs(c.DownloadDir) || c.AutoAcceptMaxMB < 0 || c.MaxClipboardImageMB < 0 {
		return errors.New("invalid device name, ports, download directory or size limits")
	}
	return nil
}

func Save(dir string, c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	return writeJSON(dir, "config.json", c)
}

type TrustedPeer struct {
	DeviceID    string            `json:"device_id"`
	DisplayName string            `json:"display_name"`
	PublicKey   ed25519.PublicKey `json:"ed25519_pub_b64"`
	PairedAt    time.Time         `json:"paired_at"`
}

func validatePeers(peers []TrustedPeer) error {
	seen := make(map[string]bool)
	for _, p := range peers {
		if p.DeviceID == "" || seen[p.DeviceID] || len(p.PublicKey) != ed25519.PublicKeySize || p.PairedAt.IsZero() {
			return errors.New("invalid or duplicate trusted peer")
		}
		seen[p.DeviceID] = true
	}
	return nil
}

func LoadPeers(dir string) ([]TrustedPeer, error) {
	data, err := os.ReadFile(filepath.Join(dir, "trusted_peers.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var peers []TrustedPeer
	if err = json.Unmarshal(data, &peers); err != nil {
		return nil, err
	}
	if err = validatePeers(peers); err != nil {
		return nil, err
	}
	return peers, nil
}

func SavePeers(dir string, peers []TrustedPeer) error {
	if err := validatePeers(peers); err != nil {
		return err
	}
	if peers == nil {
		peers = []TrustedPeer{}
	}
	return writeJSON(dir, "trusted_peers.json", peers)
}

func writeJSON(dir, name string, value any) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(value); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
