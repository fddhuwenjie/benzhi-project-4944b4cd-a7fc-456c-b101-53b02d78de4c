package evidence_summary_cache_stale_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/persistence"
	"polar-thaw/internal/workflow"
)

func TestEvidenceSummaryRefreshesAfterBatchMutation(t *testing.T) {
	ctx := context.Background()
	store, err := persistence.Open(filepath.Join(t.TempDir(), "summary-cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	service := workflow.NewService(store, evidence.Builder{})
	now := time.Now().UTC().Truncate(time.Second)
	registration := workflow.RegisterInput{
		RequestID:             "cache-register",
		BatchID:               "B-CACHE",
		CollectionSite:        "Dome-A",
		CoreDepthM:            120,
		CollectedAt:           now.Add(-time.Hour),
		Custodian:             "custodian",
		StorageTemperatureC:   -25,
		ContaminationBaseline: 1,
	}
	if _, err := service.Register(ctx, registration); err != nil {
		t.Fatal(err)
	}

	before, err := service.VerifyEvidence(ctx, registration.BatchID)
	if err != nil || before.RecordCount != 1 || before.FinalRevision != 1 {
		t.Fatalf("初始证据摘要异常: %#v err=%v", before, err)
	}

	if _, err := service.AssessRisk(ctx, registration.BatchID, workflow.RiskCommand{
		RequestID:        "cache-risk",
		ExpectedRevision: 1,
		PackagingIntact:  true,
		AssessorID:       "assessor",
	}); err != nil {
		t.Fatal(err)
	}

	after, err := service.VerifyEvidence(ctx, registration.BatchID)
	if err != nil {
		t.Fatal(err)
	}
	if after.RecordCount != 2 || after.FinalRevision != 2 || after.ChainHead == before.ChainHead {
		t.Fatalf("批次 mutation 后证据摘要必须刷新: before=%#v after=%#v", before, after)
	}
}
