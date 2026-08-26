package evidence

import (
	"testing"
	"time"

	"polar-thaw/internal/workflow"
)

func TestVerifyChainRejectsTampering(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	first, err := BuildRecord(RecordInput{BatchID: "B1", Kind: "batch.registered", Payload: []byte(`{"ok":true}`), SubmittedBy: "custodian", SubmittedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildRecord(RecordInput{BatchID: "B1", Kind: "risk.assessed", Payload: []byte(`{"level":"low"}`), SubmittedBy: "reviewer", SubmittedAt: now.Add(time.Second), PreviousDigest: first.RecordDigest})
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyChain([]workflow.EvidenceRecord{first, second}); err != nil {
		t.Fatal(err)
	}
	second.Payload = []byte(`{"level":"high"}`)
	if err := VerifyChain([]workflow.EvidenceRecord{first, second}); err == nil {
		t.Fatal("篡改载荷后校验应失败")
	}
}
