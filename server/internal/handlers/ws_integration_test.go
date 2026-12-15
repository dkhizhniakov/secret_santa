package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"secret-santa/internal/models"

	"github.com/gorilla/websocket"
)

func wsURL(srv *httptest.Server, gid, token string) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/raffles/" + gid + "/chat/ws?token=" + token
}

func TestDB_WebSocket_AuthAndRateLimit(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewServer(e.r)
	defer srv.Close()

	g, users, _ := e.raffleWithMembers(3)
	gid := g.ID.String()

	// not drawn yet
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL(srv, gid, e.token(users[0])), nil); err == nil || resp.StatusCode != 400 {
		t.Fatalf("pre-draw: err=%v resp=%v", err, resp)
	}
	if w := e.do(&users[0], "POST", "/api/raffles/"+gid+"/draw", nil); w.Code != 200 {
		t.Fatalf("draw: %d", w.Code)
	}

	// auth failures
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL(srv, gid, "garbage"), nil); err == nil || resp.StatusCode != 401 {
		t.Fatalf("bad token: err=%v", err)
	}
	outsider := e.user("out")
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL(srv, gid, e.token(outsider)), nil); err == nil || resp.StatusCode != 403 {
		t.Fatalf("outsider: err=%v", err)
	}
	// foreign origin is refused even with a valid token
	hdr := http.Header{"Origin": []string{"https://evil.example"}}
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL(srv, gid, e.token(users[0])), hdr); err == nil || resp.StatusCode != 403 {
		t.Fatalf("evil origin: err=%v resp=%v", err, resp)
	}

	// valid connection, flood
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(srv, gid, e.token(users[0])), http.Header{"Origin": []string{"http://localhost:3000"}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	const flood = 40
	for i := 0; i < flood; i++ {
		if err := conn.WriteJSON(map[string]string{"content": "hello", "role": "santa"}); err != nil {
			t.Fatal(err)
		}
	}
	rateErrors, delivered := 0, 0
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		for _, line := range strings.Split(string(data), "\n") {
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) != nil {
				continue
			}
			if _, ok := m["error"]; ok {
				rateErrors++
			} else if m["content"] == "hello" {
				delivered++
			}
		}
		if rateErrors+delivered >= flood {
			break
		}
	}
	if rateErrors == 0 {
		t.Fatalf("no rate-limit errors after flooding %d messages (delivered %d)", flood, delivered)
	}
	if delivered > msgBurst+3 {
		t.Fatalf("delivered %d messages, burst is %d", delivered, msgBurst)
	}
	var stored int64
	e.db.Model(&models.Message{}).Where("group_id = ?", g.ID).Count(&stored)
	if stored > int64(msgBurst+3) || stored == 0 {
		t.Fatalf("stored %d", stored)
	}
	// stored encrypted, not plaintext
	var raw models.Message
	e.db.Where("group_id = ?", g.ID).First(&raw)
	if raw.Content == "hello" || raw.Content == "" {
		t.Fatalf("message not encrypted at rest: %q", raw.Content)
	}
}
