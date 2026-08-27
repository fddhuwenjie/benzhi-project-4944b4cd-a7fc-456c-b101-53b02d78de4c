package evidenceverificationcontext_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"polar-thaw/internal/workflow"
)

type contextStore struct {
	snapshot      workflow.Snapshot
	records       []workflow.EvidenceRecord
	cancel        context.CancelFunc
	evidenceReads int
}

func (s *contextStore) Get(context.Context, string) (workflow.Snapshot, error) {
	return s.snapshot, nil
}
func (s *contextStore) FindRequest(context.Context, string) (string, []byte, bool, error) {
	return "", nil, false, nil
}
func (s *contextStore) Commit(context.Context, workflow.Commit) (workflow.CommitResult, error) {
	return workflow.CommitResult{}, errors.New("unexpected commit")
}
func (s *contextStore) Evidence(context.Context, string) ([]workflow.EvidenceRecord, error) {
	s.evidenceReads++
	if s.evidenceReads == 2 {
		s.cancel()
	}
	return append([]workflow.EvidenceRecord(nil), s.records...), nil
}
func (s *contextStore) Archived(context.Context, string) (workflow.SealedArchive, error) {
	return workflow.SealedArchive{}, workflow.ErrNotFound
}
func (s *contextStore) VerifyBatchEvidence(ctx context.Context, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}
func (s *contextStore) VerifyIntegrity(context.Context) error { return nil }
func (s *contextStore) Close() error                          { return nil }

type archiveBuilder struct{}

func (archiveBuilder) BuildArchive(workflow.IceCoreBatch, []workflow.EvidenceRecord) ([]byte, string, error) {
	return nil, "", errors.New("unexpected archive build")
}
func (archiveBuilder) VerifyArchive([]byte, string) bool { return true }

// TestCancelledEvidenceVerificationDoesNotReportSuccess proves that a
// cancelled read-only verification must not cross the service/store boundary
// as a successful summary.
func TestCancelledEvidenceVerificationDoesNotReportSuccess(t *testing.T) {
	batch := workflow.IceCoreBatch{BatchID: "BATCH-CANCEL", Status: workflow.StatusRegistered, Revision: 1}
	payload := []byte(`{"batch_id":"BATCH-CANCEL","status":"registered","revision":1}`)
	store := &contextStore{
		snapshot: workflow.Snapshot{BatchID: batch.BatchID, Revision: batch.Revision, Payload: payload},
		records:  []workflow.EvidenceRecord{{BatchID: batch.BatchID, EvidenceID: "ev-1", Kind: "batch.registered", SubmittedAt: time.Unix(1, 0).UTC(), RecordDigest: "digest-1"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store.cancel = cancel
	service := workflow.NewService(store, archiveBuilder{})

	_, err := service.VerifyEvidence(ctx, batch.BatchID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancelled verification to fail with context.Canceled, got err=%v", err)
	}
}
