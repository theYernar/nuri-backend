package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

const (
	EventPairRequestCreated   = "pair_request.created"
	EventPairRequestDeclined  = "pair_request.declined"
	EventPairRequestCancelled = "pair_request.cancelled"
	EventPairRequestExpired   = "pair_request.expired"
	EventPairCreated          = "pair.created"
	EventPairUpdated          = "pair.updated"
	EventPairEnded            = "pair.ended"
	EventMomentCreated        = "moment.created"
	EventReactionUpdated      = "reaction.updated"
	EventMoodUpdated          = "mood.updated"
	EventPartnerUpdated       = "partner.updated"
)

type Event struct {
	Type    string    `json:"type"`
	TS      time.Time `json:"ts"`
	Payload any       `json:"payload,omitempty"`
}

func NewEvent(eventType string, payload any) Event {
	return Event{
		Type:    eventType,
		TS:      time.Now().UTC(),
		Payload: payload,
	}
}

type Publisher interface {
	SendToUser(userID uuid.UUID, event Event)
}

const maxConnectionsPerUser = 3

type client struct {
	userID      uuid.UUID
	conn        *websocket.Conn
	send        chan []byte
	connectedAt time.Time
}

type Hub struct {
	log     *slog.Logger
	mu      sync.RWMutex
	clients map[uuid.UUID]map[*client]struct{}
}

func NewHub(log *slog.Logger) *Hub {
	return &Hub{
		log:     log,
		clients: make(map[uuid.UUID]map[*client]struct{}),
	}
}

func (h *Hub) SendToUser(userID uuid.UUID, event Event) {
	data, err := json.Marshal(event)
	if err != nil {
		h.log.Error("marshal ws event failed", "type", event.Type, "err", err)
		return
	}

	h.mu.RLock()
	userClients := h.clients[userID]
	targets := make([]*client, 0, len(userClients))
	for c := range userClients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.send <- data:
		default:
			// Slow consumer: drop connection so client reconnects and re-syncs state.
			_ = c.conn.Close(websocket.StatusPolicyViolation, "slow consumer")
		}
	}
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Auth is enforced via Authorization: Bearer header before upgrade.
	})
	if err != nil {
		h.log.Debug("ws accept failed", "user_id", userID, "err", err)
		return
	}
	conn.SetReadLimit(4096)

	c := &client{
		userID:      userID,
		conn:        conn,
		send:        make(chan []byte, 32),
		connectedAt: time.Now(),
	}
	h.register(c)
	defer func() {
		h.unregister(c)
		_ = conn.CloseNow()
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Reader goroutine: drains incoming control/text frames until disconnect.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "closing")
			return
		case msg := <-c.send:
			writeCtx, writeCancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, msg)
			writeCancel()
			if err != nil {
				return
			}
		case <-pingTicker.C:
			pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pingCtx)
			pingCancel()
			if err != nil {
				return
			}
		}
	}
}

func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for uid, set := range h.clients {
		for c := range set {
			_ = c.conn.Close(websocket.StatusGoingAway, "server shutting down")
		}
		delete(h.clients, uid)
	}
}

func (h *Hub) register(c *client) {
	var evicted []*client

	h.mu.Lock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*client]struct{})
	}
	set := h.clients[c.userID]
	for len(set) >= maxConnectionsPerUser {
		var oldest *client
		for existing := range set {
			if oldest == nil || existing.connectedAt.Before(oldest.connectedAt) {
				oldest = existing
			}
		}
		if oldest == nil {
			break
		}
		delete(set, oldest)
		evicted = append(evicted, oldest)
	}
	set[c] = struct{}{}
	h.mu.Unlock()

	for _, old := range evicted {
		_ = old.conn.Close(websocket.StatusPolicyViolation, "too many connections")
	}
}

func (h *Hub) ConnectionCount(userID uuid.UUID) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID])
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if set := h.clients[c.userID]; set != nil {
		delete(set, c)
		if len(set) == 0 {
			delete(h.clients, c.userID)
		}
	}
}
