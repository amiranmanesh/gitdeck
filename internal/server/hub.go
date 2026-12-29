package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type client struct {
	send chan []byte
	sub  string
}

// Hub fans events out to connected browsers.
type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
	subs    map[string]int
	onFull  func(repoID string, on bool)
}

func newHub(onFull func(string, bool)) *Hub {
	return &Hub{clients: map[*client]struct{}{}, subs: map[string]int{}, onFull: onFull}
}

type event struct {
	T       string   `json:"t"`
	ID      string   `json:"id,omitempty"`
	Summary *Summary `json:"s,omitempty"`
}

func (h *Hub) broadcast(ev event, only string) {
	b, _ := json.Marshal(ev)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if only != "" && c.sub != only {
			continue
		}
		select {
		case c.send <- b:
		default:
			// a client that cannot keep up is dropped; it reconnects and reloads
			close(c.send)
			delete(h.clients, c)
			h.unsubLocked(c.sub)
		}
	}
}

func (h *Hub) unsubLocked(id string) {
	if id == "" {
		return
	}
	h.subs[id]--
	if h.subs[id] <= 0 {
		delete(h.subs, id)
		go h.onFull(id, false)
	}
}

func (h *Hub) subscribe(c *client, id string) {
	h.mu.Lock()
	if c.sub == id {
		h.mu.Unlock()
		return
	}
	h.unsubLocked(c.sub)
	c.sub = id
	first := false
	if id != "" {
		h.subs[id]++
		first = h.subs[id] == 1
	}
	h.mu.Unlock()
	if first {
		h.onFull(id, true)
	}
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
		h.unsubLocked(c.sub)
	}
	h.mu.Unlock()
}

// Subscribed lists the repos somebody is looking at.
func (h *Hub) Subscribed() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.subs))
	for id := range h.subs {
		out = append(out, id)
	}
	return out
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4096)
	c := &client{send: make(chan []byte, 64)}
	s.hub.mu.Lock()
	s.hub.clients[c] = struct{}{}
	s.hub.mu.Unlock()
	defer s.hub.remove(c)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	go func() {
		defer cancel()
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case b, ok := <-c.send:
				if !ok {
					return
				}
				wctx, wc := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wctx, websocket.MessageText, b)
				wc()
				if err != nil {
					return
				}
			case <-tick.C:
				pctx, pc := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Ping(pctx)
				pc()
				if err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			Sub *string `json:"sub"`
		}
		if json.Unmarshal(data, &m) == nil && m.Sub != nil {
			id := *m.Sub
			if id != "" && s.reg.Get(id) == nil {
				id = ""
			}
			s.hub.subscribe(c, id)
		}
	}
}
