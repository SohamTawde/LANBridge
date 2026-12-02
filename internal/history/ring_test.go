package history

import "testing"

func TestRing(t *testing.T) {
	var r Ring
	for i := 0; i < 30; i++ {
		r.Add(Event{Bytes: int64(i)})
	}
	s := r.Recent()
	if len(s) != 25 || s[0].Bytes != 29 || s[24].Bytes != 5 {
		t.Fatal(s)
	}
}
