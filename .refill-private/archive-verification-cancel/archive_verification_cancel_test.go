package archiveverificationcancel_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"polar-thaw/internal/workflow"
)

type cancelStore struct {
	cancel        context.CancelFunc
	evidenceCalls int
	batch         workflow.IceCoreBatch
	arch          workflow.SealedArchive
}

func (s *cancelStore) Get(context.Context, string) (workflow.Snapshot, error) {
	payload, _ := json.Marshal(s.batch)
	return workflow.Snapshot{BatchID: s.batch.BatchID, Revision: s.batch.Revision, Payload: payload}, nil
}
func (s *cancelStore) FindRequest(context.Context, string) (string, []byte, bool, error) {
	return "", nil, false, nil
}
func (s *cancelStore) Commit(context.Context, workflow.Commit) (workflow.CommitResult, error) {
	return workflow.CommitResult{}, errors.New("未预期的 Commit")
}
func (s *cancelStore) Evidence(context.Context, string) ([]workflow.EvidenceRecord, error) {
	s.evidenceCalls++
	if s.evidenceCalls == 2 {
		s.cancel()
	}
	return []workflow.EvidenceRecord{}, nil
}
func (s *cancelStore) Archived(context.Context, string) (workflow.SealedArchive, error) {
	return s.arch, nil
}
func (s *cancelStore) VerifyBatchEvidence(ctx context.Context, _ string) error {
	return ctx.Err()
}
func (s *cancelStore) VerifyIntegrity(context.Context) error { return nil }
func (s *cancelStore) Close() error                          { return nil }

type archiveBuilder struct{}

func (archiveBuilder) BuildArchive(workflow.IceCoreBatch, []workflow.EvidenceRecord) ([]byte, string, error) {
	return []byte(`{}`), "digest", nil
}
func (archiveBuilder) VerifyArchive([]byte, string) bool { return true }

func TestCancelledArchivedVerificationPropagatesContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &cancelStore{
		cancel: cancel,
		batch: workflow.IceCoreBatch{
			BatchID:  "B-ARCHIVE-CANCEL",
			Revision: 1,
			Status:   workflow.StatusArchived,
			Decision: &workflow.ReviewDecision{Decision: "release"},
		},
		arch: workflow.SealedArchive{BatchID: "B-ARCHIVE-CANCEL", FinalRevision: 1, Decision: "release", Body: []byte(`{}`), Digest: "digest"},
	}
	service := workflow.NewService(store, archiveBuilder{})

	_, _, _, _, err := service.VerifyArchived(ctx, "B-ARCHIVE-CANCEL", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("封存档案校验取消应传播 context.Canceled，实际错误: %v", err)
	}
}
