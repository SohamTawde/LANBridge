package pairing

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenSingleUseAndExpiry(t *testing.T) {
	var tokens Tokens
	s, err := tokens.Issue()
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if tokens.Consume(s) {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatal("successful redemptions", successes.Load())
	}
	s, err = tokens.Issue()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := hex.DecodeString(s)
	tokens.expires[sha256.Sum256(raw)] = time.Now().Add(-time.Second)
	if tokens.Consume(s) {
		t.Fatal("accepted expired token")
	}
}
