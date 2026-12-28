package main

import (
	"encoding/json"
	"strings"
	"unicode"
)

const (
	prefix        = "LANBRIDGE"
	database      = "lanbridge"
	defaultListen = "127.0.0.1:8443"
	bodyLimit     = 4096
	microphone    = "()"
)

var assets = map[string]bool{"/index.html": true, "/scene.js": true, "/style.css": true, "/link.svg": true, "/devices.svg": true, "/folder.svg": true, "/pc-dark.png": true, "/pc-light.png": true, "/phone-dark.png": true, "/phone-light.png": true}

func validated(raw []byte) []byte {
	var labels []string
	if !strict(raw, &labels) || len(labels) < 1 || len(labels) > 12 {
		return nil
	}
	seen := map[string]bool{}
	for _, label := range labels {
		if len(label) > 80 || strings.TrimSpace(label) != label || label == "" || seen[strings.ToLower(label)] {
			return nil
		}
		for _, r := range label {
			if !unicode.IsPrint(r) {
				return nil
			}
		}
		seen[strings.ToLower(label)] = true
	}
	data, _ := json.Marshal(labels)
	return data
}
