package handler

import (
	"log/slog"
	"net/http"

	"github.com/theYernar/nuri-backend/internal/service"
)

type MoodHandler struct {
	log   *slog.Logger
	moods *service.MoodService
}

func NewMoodHandler(log *slog.Logger, moods *service.MoodService) *MoodHandler {
	return &MoodHandler{
		log:   log,
		moods: moods,
	}
}

func (h *MoodHandler) SetMood(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	var body struct {
		Emoji string  `json:"emoji"`
		Text  *string `json:"text"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	mood, err := h.moods.SetMood(r.Context(), u.ID, body.Emoji, body.Text)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mood": toMoodDTO(mood),
	})
}

func (h *MoodHandler) DeleteMood(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	if err := h.moods.DeleteMood(r.Context(), u.ID); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
