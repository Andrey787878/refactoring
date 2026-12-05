package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/service/discipline"
	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/dto"
	mw "github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/middleware"
)

// DisciplineHandler собирает зависимости для /api/disciplines/*.
type DisciplineHandler struct {
	svc *discipline.Service
}

func NewDisciplineHandler(svc *discipline.Service) *DisciplineHandler {
	return &DisciplineHandler{svc: svc}
}

// List godoc
//
//	@Summary	Список дисциплин
//	@Tags		disciplines
//	@Produce	json
//	@Param		limit	query		int	false	"Лимит (default 50)"
//	@Param		offset	query		int	false	"Смещение (default 0)"
//	@Success	200		{object}	dto.DisciplinesListResponse
//	@Failure	401		{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines [get]
func (h *DisciplineHandler) List(w http.ResponseWriter, r *http.Request) {
	limit := parseInt32(r.URL.Query().Get("limit"), 50)
	offset := parseInt32(r.URL.Query().Get("offset"), 0)
	// Клипаем до диапазона сервиса, чтобы response отражал реальный limit.
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	items, total, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.DisciplinesListResponse{
		Items: dto.FromDisciplines(items), Total: total, Limit: limit, Offset: offset,
	})
}

// Get godoc
//
//	@Summary	Дисциплина по ID
//	@Tags		disciplines
//	@Produce	json
//	@Param		id	path		string	true	"UUID дисциплины"
//	@Success	200	{object}	dto.DisciplineResponse
//	@Failure	404	{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id} [get]
func (h *DisciplineHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	d, err := h.svc.Get(r.Context(), id)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.FromDiscipline(d))
}

// Create godoc
//
//	@Summary	Создать дисциплину
//	@Tags		disciplines
//	@Accept		json
//	@Produce	json
//	@Param		body	body		dto.CreateDisciplineRequest	true	"Данные дисциплины"
//	@Success	201		{object}	dto.DisciplineResponse
//	@Failure	400		{object}	dto.ErrorResponse
//	@Failure	409		{object}	dto.ErrorResponse	"Code или Name уже заняты"
//	@Security	BearerAuth
//	@Router		/api/disciplines [post]
func (h *DisciplineHandler) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	var req dto.CreateDisciplineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	d, err := h.svc.Create(r.Context(), discipline.CreateInput{
		Name:        req.Name,
		Code:        req.Code,
		Description: req.Description,
		ExternalID:  req.ExternalID,
		Source:      req.Source,
	}, actorID)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, dto.FromDiscipline(d))
}

// Update godoc
//
//	@Summary	Обновить дисциплину
//	@Tags		disciplines
//	@Accept		json
//	@Produce	json
//	@Param		id		path		string						true	"UUID дисциплины"
//	@Param		body	body		dto.UpdateDisciplineRequest	true	"Поля для обновления"
//	@Success	200		{object}	dto.DisciplineResponse
//	@Failure	404		{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id} [patch]
func (h *DisciplineHandler) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	var req dto.UpdateDisciplineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	d, err := h.svc.Update(r.Context(), id, discipline.UpdateInput{
		Name:        req.Name,
		Code:        req.Code,
		Description: req.Description,
	}, actorID)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.FromDiscipline(d))
}

// Delete godoc
//
//	@Summary	Удалить дисциплину (soft-delete)
//	@Tags		disciplines
//	@Param		id	path	string	true	"UUID дисциплины"
//	@Success	204
//	@Failure	404	{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id} [delete]
func (h *DisciplineHandler) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.SoftDelete(r.Context(), id, actorID); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Restore godoc
//
//	@Summary	Восстановить дисциплину
//	@Tags		disciplines
//	@Param		id	path	string	true	"UUID дисциплины"
//	@Success	204
//	@Failure	404	{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/restore [post]
func (h *DisciplineHandler) Restore(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.Restore(r.Context(), id, actorID); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseURLUUID извлекает UUID из chi URL-параметра, отвечает 400 при невалидном.
func parseURLUUID(w http.ResponseWriter, r *http.Request, key string) (uuid.UUID, bool) {
	raw := chi.URLParam(r, key)
	id, err := uuid.Parse(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_uuid", key+" не является UUID")
		return uuid.Nil, false
	}
	return id, true
}

// parseInt32 — для query-параметров пагинации.
func parseInt32(raw string, def int32) int32 {
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return def
	}
	return int32(v)
}

// mapDisciplineError маппит sentinel-ошибки сервиса в HTTP-коды.
func mapDisciplineError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, discipline.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "дисциплина не найдена")
	case errors.Is(err, discipline.ErrCodeTaken):
		writeError(w, http.StatusConflict, "code_taken", "code уже используется")
	case errors.Is(err, discipline.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "name уже используется")
	case errors.Is(err, discipline.ErrExternalIDTaken):
		writeError(w, http.StatusConflict, "external_id_taken", "external_id уже используется")
	case errors.Is(err, discipline.ErrAlreadyExists):
		writeError(w, http.StatusConflict, "already_exists", "привязка уже существует")
	case errors.Is(err, discipline.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", "внутренняя ошибка сервиса")
	}
}
