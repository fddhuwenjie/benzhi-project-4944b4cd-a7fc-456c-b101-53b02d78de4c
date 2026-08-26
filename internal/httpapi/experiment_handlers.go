package httpapi

import (
	"net/http"

	"polar-thaw/internal/workflow"
)

func (s *Server) SubmitPlan(w http.ResponseWriter, r *http.Request) {
	var input workflow.PlanCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.SubmitPlan(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) DecidePlan(w http.ResponseWriter, r *http.Request) {
	var input workflow.PlanDecisionCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.DecidePlan(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) SubmitReadiness(w http.ResponseWriter, r *http.Request) {
	var input workflow.ReadinessCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.SubmitReadiness(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) RecordObservation(w http.ResponseWriter, r *http.Request) {
	var input workflow.ObservationCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.RecordObservation(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) ReportAnomaly(w http.ResponseWriter, r *http.Request) {
	var input workflow.AnomalyCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.ReportAnomaly(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) CorrectAnomaly(w http.ResponseWriter, r *http.Request) {
	var input workflow.CorrectionCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.CorrectAnomaly(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) ReviewBatch(w http.ResponseWriter, r *http.Request) {
	var input workflow.ReviewCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.Review(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}
