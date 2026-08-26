package httpapi

import "net/http"

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.Health)
	s.mux.HandleFunc("POST /v1/ice-core-batches", requireRole(s.RegisterBatch))
	s.mux.HandleFunc("GET /v1/ice-core-batches/{batchID}", s.GetBatch)
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/risk-assessments", requireRole(s.AssessRisk))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/thaw-plans", requireRole(s.SubmitPlan))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/plan-decisions", requireRole(s.DecidePlan))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/readiness-gates", requireRole(s.SubmitReadiness))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/observations", requireRole(s.RecordObservation))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/anomalies", requireRole(s.ReportAnomaly))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/corrective-actions", requireRole(s.CorrectAnomaly))
	s.mux.HandleFunc("POST /v1/ice-core-batches/{batchID}/reviews", requireRole(s.ReviewBatch))
	s.mux.HandleFunc("GET /v1/ice-core-batches/{batchID}/archive", s.GetArchive)
	s.mux.HandleFunc("GET /v1/ice-core-batches/{batchID}/evidence-summary", s.GetEvidenceSummary)
}

func (s *Server) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "polar-thaw-api"})
}
