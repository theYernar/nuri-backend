package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/service"
)

type MomentHandler struct {
	log            *slog.Logger
	moments        *service.MomentService
	signer         *media.Signer
	maxUploadBytes int64
}

func NewMomentHandler(log *slog.Logger, moments *service.MomentService, signer *media.Signer, maxUploadBytes int64) *MomentHandler {
	return &MomentHandler{
		log:            log,
		moments:        moments,
		signer:         signer,
		maxUploadBytes: maxUploadBytes,
	}
}

func (h *MomentHandler) CreateMoment(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)

	var in service.CreateMomentInput
	ct := r.Header.Get("Content-Type")

	if strings.HasPrefix(ct, "application/json") {
		var body struct {
			Type    domain.MomentType `json:"type"`
			Text    string            `json:"text"`
			BGColor string            `json:"bg_color"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			writeError(w, r, h.log, err)
			return
		}
		in = service.CreateMomentInput{
			Type:    body.Type,
			Text:    body.Text,
			BGColor: body.BGColor,
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, h.maxUploadBytes+64*1024)
		if err := r.ParseMultipartForm(h.maxUploadBytes + 64*1024); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, r, h.log, domain.ErrPayloadTooLarge)
				return
			}
			writeError(w, r, h.log, domain.NewValidationError("invalid multipart form data"))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}

		in.Type = domain.MomentType(strings.TrimSpace(r.FormValue("type")))
		in.Source = strings.TrimSpace(r.FormValue("source"))
		in.Text = r.FormValue("text")
		in.BGColor = r.FormValue("bg_color")

		if f, _, err := r.FormFile("file"); err == nil {
			data, readErr := io.ReadAll(io.LimitReader(f, h.maxUploadBytes+1))
			_ = f.Close()
			if readErr != nil {
				var maxErr *http.MaxBytesError
				if errors.As(readErr, &maxErr) {
					writeError(w, r, h.log, domain.ErrPayloadTooLarge)
					return
				}
				writeError(w, r, h.log, domain.NewValidationError("failed to read file"))
				return
			}
			if int64(len(data)) > h.maxUploadBytes {
				writeError(w, r, h.log, domain.ErrPayloadTooLarge)
				return
			}
			in.FileBytes = data
		} else if !errors.Is(err, http.ErrMissingFile) {
			writeError(w, r, h.log, domain.NewValidationError("failed to read file field"))
			return
		}
	}

	moment, err := h.moments.CreateMoment(r.Context(), u.ID, in)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"moment": toMomentDTO(moment, h.signer),
	})
}

func (h *MomentHandler) SetReaction(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	momentID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, h.log, domain.ErrMomentNotFound)
		return
	}

	var body struct {
		Emoji string `json:"emoji"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	reaction, err := h.moments.SetReaction(r.Context(), u.ID, momentID, body.Emoji)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"reaction": toReactionDTO(reaction, true),
	})
}

func (h *MomentHandler) DeleteReaction(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	momentID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, h.log, domain.ErrMomentNotFound)
		return
	}

	if err := h.moments.DeleteReaction(r.Context(), u.ID, momentID); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
