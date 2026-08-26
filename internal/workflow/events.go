package workflow

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound     = errors.New("批次不存在")
	ErrConflict     = errors.New("revision 冲突")
	ErrInvalidState = errors.New("当前状态不允许此操作")
	ErrRequestReuse = errors.New("request_id 已被其他请求使用")
	ErrValidation   = errors.New("请求校验失败")
)

type EvidenceRecord struct {
	EvidenceID     string    `json:"evidence_id"`
	ExperimentID   string    `json:"experiment_id,omitempty"`
	BatchID        string    `json:"batch_id"`
	Kind           string    `json:"kind"`
	Payload        []byte    `json:"payload,omitempty"`
	PayloadDigest  string    `json:"payload_digest"`
	SubmittedBy    string    `json:"submitted_by"`
	SubmittedAt    time.Time `json:"submitted_at"`
	PreviousDigest string    `json:"previous_digest"`
	RecordDigest   string    `json:"record_digest"`
	ArchiveState   string    `json:"archive_state"`
}

type Snapshot struct {
	BatchID  string
	Revision int64
	Payload  []byte
}

type Commit struct {
	BatchID            string
	ExpectedRevision   int64
	NewRevision        int64
	Snapshot           []byte
	RequestID          string
	RequestFingerprint string
	Response           []byte
	EventKind          string
	EventPayload       []byte
	Actor              string
	ExperimentID       string
	OccurredAt         time.Time
}

type CommitResult struct {
	Response       []byte
	EvidenceDigest string
	Replay         bool
}

type SealedArchive struct {
	BatchID       string
	FinalRevision int64
	Body          []byte
	Digest        string
	EvidenceCount int
	ChainHead     string
	Decision      string
	SealedAt      time.Time
}

type Store interface {
	Get(context.Context, string) (Snapshot, error)
	FindRequest(context.Context, string) (fingerprint string, response []byte, found bool, err error)
	Commit(context.Context, Commit) (CommitResult, error)
	Evidence(context.Context, string) ([]EvidenceRecord, error)
	Archived(context.Context, string) (SealedArchive, error)
	VerifyBatchEvidence(context.Context, string) error
	VerifyIntegrity(context.Context) error
	Close() error
}

type ArchiveBuilder interface {
	BuildArchive(IceCoreBatch, []EvidenceRecord) ([]byte, string, error)
	VerifyArchive([]byte, string) bool
}

func allowed(status Status, candidates ...Status) bool {
	for _, candidate := range candidates {
		if status == candidate {
			return true
		}
	}
	return false
}
