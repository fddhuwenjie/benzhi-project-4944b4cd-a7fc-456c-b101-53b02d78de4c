package evidence_buffer_ownership_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/persistence"
	"polar-thaw/internal/workflow"
)

func TestEvidenceResultsKeepCallerOwnership(t *testing.T) {
	store, err := persistence.Open(filepath.Join(t.TempDir(), "ownership.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	service := workflow.NewService(store, evidence.Builder{})
	collectedAt := time.Date(2025, time.January, 2, 3, 4, 5, 0, time.UTC)
	register := func(batchID, requestID string) {
		t.Helper()
		_, err := service.Register(ctx, workflow.RegisterInput{
			RequestID:             requestID,
			BatchID:               batchID,
			CollectionSite:        "Dome-A",
			CoreDepthM:            120,
			CollectedAt:           collectedAt,
			Custodian:             "custodian",
			StorageTemperatureC:   -25,
			ContaminationBaseline: 1,
		})
		if err != nil {
			t.Fatalf("登记 %s: %v", batchID, err)
		}
	}

	register("B-ALIAS-A", "register-alias-a")
	register("B-ALIAS-B", "register-alias-b")

	first, err := store.Evidence(ctx, "B-ALIAS-A")
	if err != nil || len(first) != 1 {
		t.Fatalf("读取第一批证据: count=%d err=%v", len(first), err)
	}
	wantBatchID := first[0].BatchID
	wantEvidenceID := first[0].EvidenceID
	wantPayload := append([]byte(nil), first[0].Payload...)

	second, err := store.Evidence(ctx, "B-ALIAS-B")
	if err != nil || len(second) != 1 {
		t.Fatalf("读取第二批证据: count=%d err=%v", len(second), err)
	}
	if first[0].BatchID != wantBatchID || first[0].EvidenceID != wantEvidenceID || string(first[0].Payload) != string(wantPayload) {
		t.Fatalf("第一批已返回证据被后续查询覆盖: got_batch=%q want_batch=%q", first[0].BatchID, wantBatchID)
	}
}
