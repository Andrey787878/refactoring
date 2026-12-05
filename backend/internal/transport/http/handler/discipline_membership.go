package handler

import (
	"encoding/json"
	"net/http"

	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/service/discipline"
	"github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/dto"
	mw "github.com/MaximaRasskazov/Academic-debt-system/backend/internal/transport/http/middleware"
)

// DisciplineMembershipHandler manages teacher and student membership on disciplines.
type DisciplineMembershipHandler struct {
	svc *discipline.Service
}

func NewDisciplineMembershipHandler(svc *discipline.Service) *DisciplineMembershipHandler {
	return &DisciplineMembershipHandler{svc: svc}
}

// ListTeachers godoc
//
//	@Summary	Преподаватели дисциплины
//	@Tags		disciplines
//	@Produce	json
//	@Param		id	path		string	true	"UUID дисциплины"
//	@Success	200	{array}		dto.UserResponse
//	@Failure	404	{object}	dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/teachers [get]
func (h *DisciplineMembershipHandler) ListTeachers(w http.ResponseWriter, r *http.Request) {
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	users, err := h.svc.ListTeachers(r.Context(), id)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	out := make([]dto.UserResponse, 0, len(users))
	for _, u := range users {
		out = append(out, dto.FromUser(u))
	}
	writeJSON(w, http.StatusOK, out)
}

// AttachTeacher godoc
//
//	@Summary	Назначить преподавателя на дисциплину
//	@Tags		disciplines
//	@Accept		json
//	@Param		id		path	string						true	"UUID дисциплины"
//	@Param		body	body	dto.AttachTeacherRequest	true	"ID преподавателя"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/teachers [post]
func (h *DisciplineMembershipHandler) AttachTeacher(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	var req dto.AttachTeacherRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	if err := h.svc.AttachTeacher(r.Context(), id, req.TeacherID, actorID); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DetachTeacher godoc
//
//	@Summary	Снять преподавателя с дисциплины
//	@Tags		disciplines
//	@Param		id		path	string	true	"UUID дисциплины"
//	@Param		user_id	path	string	true	"UUID преподавателя"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/teachers/{user_id} [delete]
func (h *DisciplineMembershipHandler) DetachTeacher(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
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
	if err := h.svc.DetachTeacher(r.Context(), id, teacherID, actorID); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListStudents godoc
//
//	@Summary	Студенты дисциплины
//	@Tags		disciplines
//	@Produce	json
//	@Param		id	path		string	true	"UUID дисциплины"
//	@Success	200	{array}		dto.UserResponse
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/students [get]
func (h *DisciplineMembershipHandler) ListStudents(w http.ResponseWriter, r *http.Request) {
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	users, err := h.svc.ListStudents(r.Context(), id)
	if err != nil {
		mapDisciplineError(w, err)
		return
	}
	out := make([]dto.UserResponse, 0, len(users))
	for _, u := range users {
		out = append(out, dto.FromUser(u))
	}
	writeJSON(w, http.StatusOK, out)
}

// AttachStudent godoc
//
//	@Summary	Зачислить студента на дисциплину
//	@Tags		disciplines
//	@Accept		json
//	@Param		id		path	string						true	"UUID дисциплины"
//	@Param		body	body	dto.AttachStudentRequest	true	"Студент и период обучения"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/students [post]
func (h *DisciplineMembershipHandler) AttachStudent(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id, ok := parseURLUUID(w, r, "id")
	if !ok {
		return
	}
	var req dto.AttachStudentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "тело запроса не JSON")
		return
	}
	if err := h.svc.AttachStudent(r.Context(), id, req.StudentID, actorID, discipline.AttachStudentInput{
		AcademicYear: req.AcademicYear,
		Semester:     req.Semester,
		Source:       req.Source,
	}); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DetachStudent godoc
//
//	@Summary	Отчислить студента с дисциплины
//	@Tags		disciplines
//	@Param		id		path	string	true	"UUID дисциплины"
//	@Param		user_id	path	string	true	"UUID студента"
//	@Success	204
//	@Failure	404	{object}dto.ErrorResponse
//	@Security	BearerAuth
//	@Router		/api/disciplines/{id}/students/{user_id} [delete]
func (h *DisciplineMembershipHandler) DetachStudent(w http.ResponseWriter, r *http.Request) {
	actorID, ok := mw.UserID(r.Context())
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
	if err := h.svc.DetachStudent(r.Context(), id, studentID, actorID); err != nil {
		mapDisciplineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
