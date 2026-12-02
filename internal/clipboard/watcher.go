package clipboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"image/png"
	"sync"
	"time"
	"unicode/utf8"
)

type Format byte

const (
	Text Format = iota
	PNG
)

type Item struct {
	Format Format
	Data   []byte
}

func (i Item) valid() bool {
	switch i.Format {
	case Text:
		return len(i.Data) <= 1<<20 && utf8.Valid(i.Data)
	case PNG:
		if len(i.Data) > 10<<20 {
			return false
		}
		c, e := png.DecodeConfig(bytes.NewReader(i.Data))
		return e == nil && int64(c.Width)*int64(c.Height) <= 32<<20
	}
	return false
}

type Backend interface {
	Read(context.Context, Format) ([]byte, error)
	Write(context.Context, Item) error
}
type Watcher struct {
	Backend       Backend
	Images        bool
	MaxImageBytes int64
	mu            sync.Mutex
	paused        bool
	baseline      [2]bool
	last          [2][32]byte
	remote        map[[32]byte]time.Time
}

func (w *Watcher) Pause(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = on
	if on {
		w.baseline = [2]bool{}
	}
}
func (w *Watcher) Paused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.paused
}
func (w *Watcher) Apply(ctx context.Context, i Item) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paused || i.Format == PNG && (!w.Images || int64(len(i.Data)) > w.MaxImageBytes) {
		return errors.New("clipboard item disabled")
	}
	if !i.valid() {
		return errors.New("invalid clipboard item")
	}
	if err := w.Backend.Write(ctx, i); err != nil {
		return err
	}
	h := sha256.Sum256(i.Data)
	if w.remote == nil {
		w.remote = make(map[[32]byte]time.Time)
	}
	now := time.Now()
	for k, v := range w.remote {
		if !now.Before(v) {
			delete(w.remote, k)
		}
	}
	w.remote[h] = now.Add(2 * time.Second)
	w.last[i.Format] = h
	w.baseline[i.Format] = true
	// Native backends can re-encode a PNG. Suppress the representation a poll actually sees.
	if i.Format == PNG {
		if b, e := w.Backend.Read(ctx, PNG); e == nil && b != nil {
			h = sha256.Sum256(b)
			w.remote[h] = now.Add(2 * time.Second)
			w.last[PNG] = h
		}
	}
	return nil
}
func (w *Watcher) poll(ctx context.Context, f Format) (*Item, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paused {
		return nil, nil
	}
	b, err := w.Backend.Read(ctx, f)
	if err != nil {
		return nil, err
	}
	i := Item{f, b}
	h := sha256.Sum256(b)
	changed := w.baseline[f] && h != w.last[f]
	w.baseline[f] = true
	w.last[f] = h
	if !changed || b == nil || f == PNG && int64(len(b)) > w.MaxImageBytes || !i.valid() || time.Now().Before(w.remote[h]) {
		return nil, nil
	}
	return &i, nil
}
func (w *Watcher) Run(ctx context.Context, send func(context.Context, Item) error) error {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, f := range []Format{Text, PNG} {
			if f == PNG && !w.Images {
				continue
			}
			i, e := w.poll(ctx, f)
			if e != nil {
				return e
			}
			if i != nil {
				if e = send(ctx, *i); e != nil {
					return e
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
