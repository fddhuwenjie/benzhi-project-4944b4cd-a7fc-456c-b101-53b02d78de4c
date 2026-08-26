package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"polar-thaw/internal/workflow"
)

type RecordInput struct {
	BatchID        string
	ExperimentID   string
	Kind           string
	Payload        []byte
	SubmittedBy    string
	SubmittedAt    time.Time
	PreviousDigest string
}

type recordMaterial struct {
	BatchID        string `json:"batch_id"`
	ExperimentID   string `json:"experiment_id"`
	Kind           string `json:"kind"`
	PayloadDigest  string `json:"payload_digest"`
	SubmittedBy    string `json:"submitted_by"`
	SubmittedAt    string `json:"submitted_at"`
	PreviousDigest string `json:"previous_digest"`
}

func BuildRecord(in RecordInput) (workflow.EvidenceRecord, error) {
	if in.BatchID == "" || in.Kind == "" || in.SubmittedBy == "" || in.SubmittedAt.IsZero() {
		return workflow.EvidenceRecord{}, fmt.Errorf("证据记录缺少批次、类型、提交人或时间")
	}
	if !json.Valid(in.Payload) {
		return workflow.EvidenceRecord{}, fmt.Errorf("证据载荷不是有效 JSON")
	}
	payloadHash := sha256.Sum256(in.Payload)
	payloadDigest := hex.EncodeToString(payloadHash[:])
	material := recordMaterial{BatchID: in.BatchID, ExperimentID: in.ExperimentID, Kind: in.Kind, PayloadDigest: payloadDigest, SubmittedBy: in.SubmittedBy, SubmittedAt: in.SubmittedAt.UTC().Format(time.RFC3339Nano), PreviousDigest: in.PreviousDigest}
	canonical, err := json.Marshal(material)
	if err != nil {
		return workflow.EvidenceRecord{}, err
	}
	recordHash := sha256.Sum256(canonical)
	recordDigest := hex.EncodeToString(recordHash[:])
	return workflow.EvidenceRecord{EvidenceID: "ev-" + recordDigest[:24], ExperimentID: in.ExperimentID, BatchID: in.BatchID, Kind: in.Kind, Payload: append([]byte(nil), in.Payload...), PayloadDigest: payloadDigest, SubmittedBy: in.SubmittedBy, SubmittedAt: in.SubmittedAt.UTC(), PreviousDigest: in.PreviousDigest, RecordDigest: recordDigest, ArchiveState: "active"}, nil
}

func VerifyRecord(record workflow.EvidenceRecord) bool {
	rebuilt, err := BuildRecord(RecordInput{BatchID: record.BatchID, ExperimentID: record.ExperimentID, Kind: record.Kind, Payload: record.Payload, SubmittedBy: record.SubmittedBy, SubmittedAt: record.SubmittedAt, PreviousDigest: record.PreviousDigest})
	if err != nil {
		return false
	}
	return rebuilt.PayloadDigest == record.PayloadDigest && rebuilt.RecordDigest == record.RecordDigest && rebuilt.EvidenceID == record.EvidenceID
}
