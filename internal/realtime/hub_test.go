package realtime

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

func TestHubCapsConnectionsPerUser(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(log)
	defer hub.CloseAll()

	userID := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeWS(w, r, userID)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conns := make([]*websocket.Conn, 0, maxConnectionsPerUser+1)
	defer func() {
		for _, c := range conns {
			_ = c.CloseNow()
		}
	}()

	for i := 0; i < maxConnectionsPerUser+1; i++ {
		c, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			t.Fatalf("dial %d failed: %v", i, err)
		}
		conns = append(conns, c)
		time.Sleep(15 * time.Millisecond)
	}

	if got := hub.ConnectionCount(userID); got != maxConnectionsPerUser {
		t.Fatalf("expected at most %d active WS connections, got %d", maxConnectionsPerUser, got)
	}

	// Oldest connection (index 0) should be closed by the server.
	readCtx, readCancel := context.WithTimeout(ctx, time.Second)
	defer readCancel()
	if _, _, err := conns[0].Read(readCtx); err == nil {
		t.Fatal("expected oldest WS connection to be evicted and closed")
	}
}
