package handler

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/domain"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/service"
)

type PairHandler struct {
	log    *slog.Logger
	pairs  *service.PairService
	signer *media.Signer
}

func NewPairHandler(log *slog.Logger, pairs *service.PairService, signer *media.Signer) *PairHandler {
	return &PairHandler{
		log:    log,
		pairs:  pairs,
		signer: signer,
	}
}

func (h *PairHandler) RegenerateInviteCode(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	code, err := h.pairs.RegenerateInviteCode(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": domain.FormatInviteCode(code),
	})
}

func (h *PairHandler) CreatePairRequest(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}

	req, err := h.pairs.CreatePairRequest(r.Context(), u.ID, body.Code)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"request": toPairRequestDTO(req, h.signer),
	})
}

func (h *PairHandler) GetCurrentPairRequest(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	req, err := h.pairs.GetCurrentPairRequest(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request": toPairRequestDTO(req, h.signer),
	})
}

func (h *PairHandler) AcceptPairRequest(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	reqID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, h.log, domain.ErrRequestNotFound)
		return
	}

	state, err := h.pairs.AcceptPairRequest(r.Context(), u.ID, reqID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, toPairStateDTO(state, h.signer))
}

func (h *PairHandler) DeclinePairRequest(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	reqID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, h.log, domain.ErrRequestNotFound)
		return
	}

	newCode, err := h.pairs.DeclinePairRequest(r.Context(), u.ID, reqID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": domain.FormatInviteCode(newCode),
	})
}

func (h *PairHandler) CancelPairRequest(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	reqID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, r, h.log, domain.ErrRequestNotFound)
		return
	}

	if err := h.pairs.CancelPairRequest(r.Context(), u.ID, reqID); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *PairHandler) GetPair(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	state, err := h.pairs.GetPairState(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}
	writeJSON(w, http.StatusOK, toPairStateDTO(state, h.signer))
}

func (h *PairHandler) UpdatePair(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	var body struct {
		StartedOn NullableString `json:"started_on"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, r, h.log, err)
		return
	}
	if !body.StartedOn.Set {
		writeError(w, r, h.log, domain.NewValidationError("started_on field is required (YYYY-MM-DD or null)"))
		return
	}

	pair, err := h.pairs.UpdateStartedOn(r.Context(), u.ID, body.StartedOn.Value)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"pair": toPairDTO(*pair),
	})
}

func (h *PairHandler) Unpair(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	newCode, err := h.pairs.Unpair(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": domain.FormatInviteCode(newCode),
	})
}

func (h *PairHandler) GetWidget(w http.ResponseWriter, r *http.Request) {
	u := mustUser(r)
	state, err := h.pairs.GetWidgetState(r.Context(), u.ID)
	if err != nil {
		writeError(w, r, h.log, err)
		return
	}
	writeJSON(w, http.StatusOK, toWidgetStateDTO(state, h.signer))
}
