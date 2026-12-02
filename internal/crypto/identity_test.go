package crypto

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentFirstBoot(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := Load(dir)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- id.ID
		}()
	}
	wg.Wait()
	close(ids)
	id, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for got := range ids {
		if got != id.ID {
			t.Fatal("multiple identities generated")
		}
	}
}
func TestCorruptIdentityFailsClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "identity.key")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("accepted corrupt identity")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "broken" {
		t.Fatal("overwrote identity", err)
	}
}
