package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/repo/queries"
	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/dto"
	mw "github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/middleware"
)

// RetakeParticipantsService contains the operations needed to manage retake participants.
type RetakeParticipantsService interface {
	ListParticipants(ctx context.Context, retakeID uuid.UUID) ([]queries.RetakeParticipant, error)
	AddStudent(ctx context.Context, retakeID, studentID, debtID, actorID uuid.UUID) error
	AddTeacher(ctx context.Context, retakeID, teacherID, actorID uuid.UUID) error
	RemoveStudent(ctx context.Context, retakeID, studentID, actorID uuid.UUID) error
	RemoveTeacher(ctx context.Context, retakeID, teacherID, actorID uuid.UUID) error
}

// RetakeParticipantsHandler manages the membership of a retake.
type RetakeParticipantsHandler struct {
	svc RetakeParticipantsService
}

func NewRetakeParticipantsHandler(svc RetakeParticipantsService) *RetakeParticipantsHandler {
	return &RetakeParticipantsHandler{svc: svc}
}

// ListParticipants godoc
//
//	@Summary	Участники пересдачи
//	@Tags		retakes
//	@Produce	json
//	@Param		id	path		string	true	"UUID пересдачи"
//	@Success	200	{array}		dto.RetakeParticipantResponse
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/retakes/{id}/participants [get]
func (h *RetakeParticipantsHandler) ListParticipants(w http.ResponseWriter, r *http.Request) {
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	rows, err := h.svc.ListParticipants(r.Context(), id)
	if err != nil {
		mapRetakeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.FromRetakeParticipants(rows))
}

// AddStudent godoc
//
//	@Summary	Добавить студента на пересдачу
//	@Tags		retakes
//	@Accept		json
//	@Param		id		path	string						true	"UUID пересдачи"
//	@Param		body	body	dto.AddRetakeStudentRequest	true	"StudentID + DebtID"
//	@Success	204
//	@Failure	400	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/retakes/{id}/students [post]
func (h *RetakeParticipantsHandler) AddStudent(w http.ResponseWriter, r *http.Request) {
	userID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	var req dto.AddRetakeStudentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	if err := h.svc.AddStudent(r.Context(), id, req.StudentID, req.DebtID, userID); err != nil {
		mapRetakeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AddTeacher godoc
//
//	@Summary	Добавить преподавателя на пересдачу
//	@Tags		retakes
//	@Accept		json
//	@Param		id		path	string						true	"UUID пересдачи"
//	@Param		body	body	dto.AddRetakeTeacherRequest	true	"TeacherID"
//	@Success	204
//	@Failure	400	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/retakes/{id}/teachers [post]
func (h *RetakeParticipantsHandler) AddTeacher(w http.ResponseWriter, r *http.Request) {
	userID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	var req dto.AddRetakeTeacherRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	if err := h.svc.AddTeacher(r.Context(), id, req.TeacherID, userID); err != nil {
		mapRetakeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveStudent godoc
//
//	@Summary	Убрать студента с пересдачи
//	@Tags		retakes
//	@Param		id		path	string	true	"UUID пересдачи"
//	@Param		user_id	path	string	true	"UUID студента"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/retakes/{id}/students/{user_id} [delete]
func (h *RetakeParticipantsHandler) RemoveStudent(w http.ResponseWriter, r *http.Request) {
	userID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	studentID, ok := parseURLUUID(w, r, "user_id")
	if !ok {
		return
	}
	if err := h.svc.RemoveStudent(r.Context(), id, studentID, userID); err != nil {
		mapRetakeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RemoveTeacher godoc
//
//	@Summary	Убрать преподавателя с пересдачи
//	@Tags		retakes
//	@Param		id		path	string	true	"UUID пересдачи"
//	@Param		user_id	path	string	true	"UUID преподавателя"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/retakes/{id}/teachers/{user_id} [delete]
func (h *RetakeParticipantsHandler) RemoveTeacher(w http.ResponseWriter, r *http.Request) {
	userID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	teacherID, ok := parseURLUUID(w, r, "user_id")
	if !ok {
		return
	}
	if err := h.svc.RemoveTeacher(r.Context(), id, teacherID, userID); err != nil {
		mapRetakeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
