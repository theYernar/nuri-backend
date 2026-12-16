package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/realtime"
)

type MediaHandler struct {
	log     *slog.Logger
	storage media.Storage
	signer  *media.Signer
}

func NewMediaHandler(log *slog.Logger, storage media.Storage, signer *media.Signer) *MediaHandler {
	return &MediaHandler{
		log:     log,
		storage: storage,
		signer:  signer,
	}
}

func (h *MediaHandler) Serve(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "*")
	exp := r.URL.Query().Get("exp")
	sig := r.URL.Query().Get("sig")

	if !h.signer.Verify(key, exp, sig) {
		writeError(w, r, h.log, domain.ErrUnauthorized)
		return
	}

	rc, size, err := h.storage.Open(r.Context(), key)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusNotFound, map[string]any{
				"error": map[string]string{
					"code":    "NOT_FOUND",
					"message": "media file not found",
				},
			})
			return
		}
		writeError(w, r, h.log, err)
		return
	}
	defer rc.Close()

	maxAge := int(h.signer.TTL().Seconds())
	if maxAge <= 0 {
		maxAge = 1800
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Cache-Control", "private, max-age="+strconv.Itoa(maxAge)+", immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

type WSHandler struct {
	hub *realtime.Hub
}

func NewWSHandler(hub *realtime.Hub) *WSHandler {
	return &WSHandler{hub: hub}
}

func (h *WSHandler) Connect(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	h.hub.ServeWS(w, r, u.ID)
}

type DBPinger interface {
	Ping(ctx context.Context) error
}

type HealthHandler struct {
	db DBPinger
}

func NewHealthHandler(db DBPinger) *HealthHandler {
	return &HealthHandler{db: db}
}

func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unhealthy",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
	})
}
