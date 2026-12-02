package clipboard

import (
	"bytes"
	"context"
	"github.com/soham/lanbridge/internal/protocol"
	"testing"
)

type memory struct{ data [2][]byte }

func (m *memory) Read(_ context.Context, f Format) ([]byte, error) { return m.data[f], nil }
func (m *memory) Write(_ context.Context, i Item) error            { m.data[i.Format] = i.Data; return nil }
func TestEchoAndPause(t *testing.T) {
	ctx := context.Background()
	backend := &memory{}
	w := Watcher{Backend: backend}
	w.poll(ctx, Text)
	backend.data[Text] = []byte("local")
	if i, _ := w.poll(ctx, Text); i == nil {
		t.Fatal("local copy missing")
	}
	if e := w.Apply(ctx, Item{Text, []byte("remote")}); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 20; n++ {
		if i, _ := w.poll(ctx, Text); i != nil {
			t.Fatal("remote copy echoed")
		}
	}
	w.Pause(true)
	backend.data[Text] = []byte("private")
	w.Pause(false)
	if i, _ := w.poll(ctx, Text); i != nil {
		t.Fatal("shared clipboard from pause")
	}
}
func TestFragmentedText(t *testing.T) {
	var d Decoder
	b := bytes.Repeat([]byte{1}, 1<<20)
	var got *Item
	count := 0
	e := Send(context.Background(), Item{Text, b}, func(_ context.Context, f protocol.Frame) error {
		if e := f.Validate(); e != nil {
			return e
		}
		count++
		var e error
		got, e = d.Push(f)
		return e
	})
	if e != nil || count < 2 || got == nil || !bytes.Equal(b, got.Data) {
		t.Fatal("fragmented text", count, e)
	}
}
