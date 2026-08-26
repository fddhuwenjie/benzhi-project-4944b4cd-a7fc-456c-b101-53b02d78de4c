package httpapi

import (
	"encoding/json"
	"net/http"

	"polar-thaw/internal/workflow"
)

func (s *Server) RegisterBatch(w http.ResponseWriter, r *http.Request) {
	var input workflow.RegisterInput
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.Register(r.Context(), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, response)
}

func (s *Server) GetBatch(w http.ResponseWriter, r *http.Request) {
	batch, err := s.service.GetBatch(r.Context(), r.PathValue("batchID"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (s *Server) AssessRisk(w http.ResponseWriter, r *http.Request) {
	var input workflow.RiskCommand
	if !decodeJSON(w, r, &input) {
		return
	}
	response, err := s.service.AssessRisk(r.Context(), r.PathValue("batchID"), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) GetArchive(w http.ResponseWriter, r *http.Request) {
	archive, metadata, checks, verified, err := s.service.VerifyArchived(r.Context(), r.PathValue("batchID"), r.URL.Query().Get("expected_digest"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	var document any
	if err := json.Unmarshal(archive, &document); err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archive_digest": metadata.Digest, "final_revision": metadata.FinalRevision, "evidence_count": metadata.EvidenceCount, "chain_head": metadata.ChainHead, "sealed_at": metadata.SealedAt, "verified": verified, "verification": checks, "archive": document})
}

func (s *Server) GetEvidenceSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.service.VerifyEvidenceDigest(r.Context(), r.PathValue("batchID"), r.URL.Query().Get("expected_digest"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
