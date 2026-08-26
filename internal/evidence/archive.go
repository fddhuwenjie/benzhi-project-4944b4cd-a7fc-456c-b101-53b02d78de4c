package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"polar-thaw/internal/workflow"
)

type Builder struct{}

type archiveEvidence struct {
	EvidenceID     string `json:"evidence_id"`
	Kind           string `json:"kind"`
	PayloadDigest  string `json:"payload_digest"`
	SubmittedBy    string `json:"submitted_by"`
	SubmittedAt    string `json:"submitted_at"`
	PreviousDigest string `json:"previous_digest"`
	RecordDigest   string `json:"record_digest"`
	ArchiveState   string `json:"archive_state"`
}

type archiveDocument struct {
	Format         string                   `json:"format"`
	BatchID        string                   `json:"batch_id"`
	ExperimentID   string                   `json:"experiment_id"`
	FinalStatus    workflow.Status          `json:"final_status"`
	FinalRevision  int64                    `json:"final_revision"`
	BaselineFrozen string                   `json:"baseline_frozen_at"`
	Decision       *workflow.ReviewDecision `json:"decision"`
	EvidenceCount  int                      `json:"evidence_count"`
	ChainHead      string                   `json:"chain_head"`
	Evidence       []archiveEvidence        `json:"evidence"`
}

func (Builder) BuildArchive(batch workflow.IceCoreBatch, records []workflow.EvidenceRecord) ([]byte, string, error) {
	if err := VerifyChain(records); err != nil {
		return nil, "", err
	}
	if batch.Experiment == nil || batch.Decision == nil {
		return nil, "", fmt.Errorf("批次缺少实验或最终复核决定")
	}
	evidenceItems := make([]archiveEvidence, 0, len(records))
	for _, record := range records {
		evidenceItems = append(evidenceItems, archiveEvidence{EvidenceID: record.EvidenceID, Kind: record.Kind, PayloadDigest: record.PayloadDigest, SubmittedBy: record.SubmittedBy, SubmittedAt: record.SubmittedAt.UTC().Format(time.RFC3339Nano), PreviousDigest: record.PreviousDigest, RecordDigest: record.RecordDigest, ArchiveState: record.ArchiveState})
	}
	document := archiveDocument{Format: "polar-thaw-evidence-v1", BatchID: batch.BatchID, ExperimentID: batch.Experiment.ExperimentID, FinalStatus: batch.Status, FinalRevision: batch.Revision, BaselineFrozen: batch.BaselineFrozenAt.UTC().Format(time.RFC3339Nano), Decision: batch.Decision, EvidenceCount: len(evidenceItems), ChainHead: LastDigest(records), Evidence: evidenceItems}
	archive, err := json.Marshal(document)
	if err != nil {
		return nil, "", err
	}
	digest := sha256.Sum256(archive)
	return archive, hex.EncodeToString(digest[:]), nil
}

func (Builder) VerifyArchive(archive []byte, expectedDigest string) bool {
	if !json.Valid(archive) {
		return false
	}
	digest := sha256.Sum256(archive)
	if hex.EncodeToString(digest[:]) != expectedDigest {
		return false
	}
	var document archiveDocument
	if err := json.Unmarshal(archive, &document); err != nil {
		return false
	}
	if document.Format != "polar-thaw-evidence-v1" || document.BatchID == "" || document.ExperimentID == "" || document.FinalStatus != workflow.StatusArchived || document.Decision == nil || document.EvidenceCount != len(document.Evidence) || len(document.Evidence) == 0 {
		return false
	}
	previous := ""
	for _, item := range document.Evidence {
		if item.EvidenceID == "" || len(item.PayloadDigest) != 64 || len(item.RecordDigest) != 64 || item.PreviousDigest != previous {
			return false
		}
		if item.ArchiveState != "active" && item.ArchiveState != "sealed" {
			return false
		}
		previous = item.RecordDigest
	}
	return document.ChainHead == previous
}
