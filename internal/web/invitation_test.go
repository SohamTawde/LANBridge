package web

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/soham/lanbridge/internal/pairing"
	"nhooyr.io/websocket"
)

func TestQRTracksOnlyConnectedInvitation(t *testing.T) {
	tokens := new(pairing.Tokens)
	s, err := New(Settings{Dir: t.TempDir(), Tokens: tokens})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(s.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pair := func() (*http.Client, string) {
		jar, _ := cookiejar.New(nil)
		client := &http.Client{Transport: server.Client().Transport, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		token, e := tokens.Issue()
		if e != nil {
			t.Fatal(e)
		}
		res, e := client.Get(server.URL + "/pair?t=" + token)
		if e != nil {
			t.Fatal("pairing endpoint unavailable")
		}
		res.Body.Close()
		if res.StatusCode != http.StatusSeeOther {
			t.Fatal(res.StatusCode)
		}
		return client, InvitationID(token)
	}
	connect := func(client *http.Client) *websocket.Conn {
		conn, _, e := websocket.Dial(ctx, "wss"+strings.TrimPrefix(server.URL, "https")+"/ws", &websocket.DialOptions{HTTPClient: client, HTTPHeader: http.Header{"Origin": {server.URL}}})
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = conn.Read(ctx); e != nil {
			t.Fatal(e)
		}
		return conn
	}
	first, oldID := pair()
	if len(s.ConnectedInvitations()) != 0 {
		t.Fatal("redeeming a link does not establish a connection")
	}
	a := connect(first)
	defer a.CloseNow()
	second, newID := pair()
	if ids := s.ConnectedInvitations(); len(ids) != 1 || ids[0] != oldID || oldID == newID {
		t.Fatal("an existing phone must not acknowledge a new code")
	}
	b := connect(second)
	defer b.CloseNow()
	other := connect(second)
	defer other.CloseNow()
	if ids := s.ConnectedInvitations(); len(ids) != 2 || ids[0] != newID && ids[1] != newID {
		t.Fatal("missing connection or duplicate session")
	}
	b.CloseNow()
	other.CloseNow()
	for ctx.Err() == nil {
		if ids := s.ConnectedInvitations(); len(ids) == 1 && ids[0] == oldID {
			return
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("disconnected invitation retained")
}
