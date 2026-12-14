package handlers

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

func TestOriginChecker(t *testing.T) {
	type tc struct {
		name       string
		allowed    []string
		production bool
		origin     string
		want       bool
	}
	cases := []tc{
		{"prod allowed", []string{"https://santa.example"}, true, "https://santa.example", true},
		{"prod allowed trailing slash in config", []string{"https://santa.example/"}, true, "https://santa.example", true},
		{"prod case insensitive", []string{"https://Santa.Example"}, true, "https://santa.example", true},
		{"prod origin with trailing slash", []string{"https://santa.example"}, true, "https://santa.example/", true},
		{"prod other origin", []string{"https://santa.example"}, true, "https://evil.example", false},
		{"prod subdomain", []string{"https://santa.example"}, true, "https://x.santa.example", false},
		{"prod suffix attack", []string{"https://santa.example"}, true, "https://santa.example.evil.com", false},
		{"prod scheme mismatch", []string{"https://santa.example"}, true, "http://santa.example", false},
		{"prod port mismatch", []string{"https://santa.example"}, true, "https://santa.example:444", false},
		{"prod empty origin rejected", []string{"https://santa.example"}, true, "", false},
		{"prod localhost rejected", []string{"https://santa.example"}, true, "http://localhost:3000", false},
		{"prod null origin", []string{"https://santa.example"}, true, "null", false},
		{"prod no allowed list", nil, true, "https://santa.example", false},
		{"dev empty origin allowed", nil, false, "", true},
		{"dev localhost", nil, false, "http://localhost:3000", true},
		{"dev 127.0.0.1", nil, false, "http://127.0.0.1:5173", true},
		{"dev ipv6 loopback", nil, false, "http://[::1]:3000", true},
		{"dev evil rejected", nil, false, "https://evil.example", false},
		{"dev localhost lookalike", nil, false, "http://localhost.evil.com", false},
		{"dev configured origin", []string{"https://staging.example"}, false, "https://staging.example", true},
		{"dev multiple configured", []string{"https://a.example", "https://b.example"}, false, "https://b.example", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			chk := originChecker(c.allowed, c.production)
			r := httptest.NewRequest(http.MethodGet, "/ws", nil)
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			if got := chk(r); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func newTestClient(group, member uuid.UUID, buf int) *Client {
	return &Client{send: make(chan []byte, buf), userID: uuid.New(), memberID: member, groupID: group}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func (h *Hub) clientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func TestHub_BroadcastRouting(t *testing.T) {
	h := NewHub(nil, make([]byte, 32))
	go h.Run()
	g, santa, giftee, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cs, cg, co := newTestClient(g, santa, 4), newTestClient(g, giftee, 4), newTestClient(g, other, 4)
	cOtherGroup := newTestClient(uuid.New(), santa, 4) // same member id, different group
	for _, c := range []*Client{cs, cg, co, cOtherGroup} {
		h.register <- c
	}
	waitFor(t, func() bool { return h.clientCount() == 4 })

	h.broadcast <- &BroadcastMessage{GroupID: g, SantaID: santa, GifteeID: giftee, Message: &ChatMessage{Content: "hi"}}
	for _, c := range []*Client{cs, cg} {
		select {
		case <-c.send:
		case <-time.After(time.Second):
			t.Fatal("pair member did not receive message")
		}
	}
	time.Sleep(20 * time.Millisecond)
	if len(co.send) != 0 || len(cOtherGroup.send) != 0 {
		t.Fatal("message leaked to a non-pair client or another group")
	}
}

func TestHub_SlowClientDropped(t *testing.T) {
	h := NewHub(nil, make([]byte, 32))
	go h.Run()
	g, santa, giftee := uuid.New(), uuid.New(), uuid.New()
	slow := newTestClient(g, santa, 1)
	h.register <- slow
	waitFor(t, func() bool { return h.clientCount() == 1 })
	for i := 0; i < 3; i++ {
		h.broadcast <- &BroadcastMessage{GroupID: g, SantaID: santa, GifteeID: giftee, Message: &ChatMessage{Content: "x"}}
	}
	waitFor(t, func() bool { return h.clientCount() == 0 })
	// channel closed after buffered message is drained
	<-slow.send
	if _, ok := <-slow.send; ok {
		t.Fatal("send channel should be closed")
	}
	// unregistering an already dropped client must not panic (double close)
	h.unregister <- slow
	time.Sleep(20 * time.Millisecond)
}

func TestHub_ConcurrentRegisterUnregisterBroadcast(t *testing.T) {
	h := NewHub(nil, make([]byte, 32))
	go h.Run()
	g := uuid.New()
	santa, giftee := uuid.New(), uuid.New()

	var wg sync.WaitGroup
	var received atomic.Int64
	const workers = 40
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			member := santa
			if i%2 == 1 {
				member = giftee
			}
			c := newTestClient(g, member, 8)
			h.register <- c
			done := make(chan struct{})
			go func() { // consumer, like writePump
				for range c.send {
					received.Add(1)
				}
				close(done)
			}()
			for k := 0; k < 25; k++ {
				h.broadcast <- &BroadcastMessage{GroupID: g, SantaID: santa, GifteeID: giftee, Message: &ChatMessage{Content: "m"}}
				h.sendTo(c, []byte(`{"error":"x"}`)) // concurrent with possible close by Run
			}
			h.unregister <- c
			<-done // channel must get closed by the hub (exactly once, no panic)
		}(i)
	}
	wg.Wait()
	waitFor(t, func() bool { return h.clientCount() == 0 })
	if received.Load() == 0 {
		t.Fatal("nothing delivered")
	}
}

func TestHub_SendToUnregisteredIsNoop(t *testing.T) {
	h := NewHub(nil, make([]byte, 32))
	c := newTestClient(uuid.New(), uuid.New(), 1)
	h.sendTo(c, []byte("x")) // not registered: must not block or panic
	if len(c.send) != 0 {
		t.Fatal("data queued for unregistered client")
	}
}

func TestPerConnectionLimiterConfig(t *testing.T) {
	l := rate.NewLimiter(msgRatePerSec, msgBurst)
	allowed := 0
	for i := 0; i < 100; i++ {
		if l.Allow() {
			allowed++
		}
	}
	if allowed < msgBurst || allowed > msgBurst+2 {
		t.Fatalf("allowed %d of 100 instant messages, expected ~%d", allowed, msgBurst)
	}
}
