package ipc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalControl(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, dir, func(_ context.Context, r Request) (string, error) { return r.Args[0], nil })
	}()
	for {
		if _, e := os.Stat(filepath.Join(dir, "control.json")); e == nil {
			break
		}
		select {
		case e := <-done:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	got, e := Call(ctx, dir, Request{"clip", []string{"pause"}})
	if e != nil || got != "pause" {
		t.Fatal(got, e)
	}
	if _, e = Call(ctx, dir, Request{"clip", []string{"bad"}}); e == nil {
		t.Fatal("accepted invalid command")
	}
	cancel()
	<-done
}
