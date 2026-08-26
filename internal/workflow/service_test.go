package workflow_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/persistence"
	"polar-thaw/internal/quality"
	"polar-thaw/internal/workflow"
)

func TestCompleteReleaseAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store, err := persistence.Open(filepath.Join(t.TempDir(), "workflow.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := workflow.NewService(store, evidence.Builder{})
	now := time.Now().UTC().Truncate(time.Second)
	registration := workflow.RegisterInput{RequestID: "r-01", BatchID: "B-001", CollectionSite: "Dome-A", CoreDepthM: 100, CollectedAt: now.Add(-time.Hour), Custodian: "custodian", StorageTemperatureC: -25, ContaminationBaseline: 1}
	created, err := service.Register(ctx, registration)
	if err != nil || created.Revision != 1 {
		t.Fatalf("登记失败: %#v %v", created, err)
	}
	replay, err := service.Register(ctx, registration)
	if err != nil || !replay.IdempotentReplay || replay.EvidenceDigest == "" {
		t.Fatalf("幂等重放失败: %#v %v", replay, err)
	}
	risk := workflow.RiskCommand{RequestID: "r-02", ExpectedRevision: 1, PackagingIntact: true, AssessorID: "assessor"}
	if _, err := service.AssessRisk(ctx, registration.BatchID, risk); err != nil {
		t.Fatal(err)
	}
	_, err = service.AssessRisk(ctx, registration.BatchID, workflow.RiskCommand{RequestID: "r-conflict", ExpectedRevision: 1, PackagingIntact: true, AssessorID: "assessor"})
	if !errors.Is(err, workflow.ErrConflict) {
		t.Fatalf("旧 revision 应冲突，实际: %v", err)
	}
	plan := quality.PlanInput{ProtocolVersion: "1.0", WindowStart: now.Add(time.Hour), WindowEnd: now.Add(2 * time.Hour), InstrumentSet: []string{"T-1"}, OperatorID: "operator", TargetTempC: 4, MaxDurationMin: 60, Controls: []string{"blank-control"}}
	if _, err := service.SubmitPlan(ctx, registration.BatchID, workflow.PlanCommand{RequestID: "r-03", ExpectedRevision: 2, ExperimentID: "E-1", Plan: plan, SubmittedBy: "operator"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DecidePlan(ctx, registration.BatchID, workflow.PlanDecisionCommand{RequestID: "r-04", ExpectedRevision: 3, Decision: "approve", ReviewerID: "supervisor", Notes: "符合要求"}); err != nil {
		t.Fatal(err)
	}
	gateInput := quality.ReadinessInput{CheckedAt: now, Calibrations: []quality.CalibrationEvidence{{InstrumentID: "T-1", CalibratedAt: now.Add(-time.Hour), ValidUntil: now.Add(3 * time.Hour), Certificate: "cert"}}, EnvironmentTempC: 18, EnvironmentRH: 30, CleanBenchParticle: 5, OperatorID: "operator", QualificationID: "qual", QualificationUntil: now.Add(3 * time.Hour)}
	if _, err := service.SubmitReadiness(ctx, registration.BatchID, workflow.ReadinessCommand{RequestID: "r-05", ExpectedRevision: 4, Evidence: gateInput, SubmittedBy: "gate-reviewer"}); err != nil {
		t.Fatal(err)
	}
	observation := workflow.Observation{ObservationID: "O-1", Step: "finish", RecordedAt: now.Add(90 * time.Minute), ElapsedMinutes: 30, TemperatureC: 4, ContaminationPPB: 1.1, Aliquots: []workflow.Aliquot{{AliquotID: "A-1", VolumeML: 5, Container: "vial"}}, Final: true}
	if _, err := service.RecordObservation(ctx, registration.BatchID, workflow.ObservationCommand{RequestID: "r-06", ExpectedRevision: 5, Observation: observation, RecordedBy: "operator"}); err != nil {
		t.Fatal(err)
	}
	reviewCommand := workflow.ReviewCommand{RequestID: "r-07", ExpectedRevision: 6, Decision: "release", ReviewerID: "independent", Opinion: "同意放行", Signature: "signature"}
	if _, err := service.Review(ctx, registration.BatchID, reviewCommand); err != nil {
		t.Fatal(err)
	}
	replayedReview, err := service.Review(ctx, registration.BatchID, reviewCommand)
	if err != nil || !replayedReview.IdempotentReplay || replayedReview.Revision != 7 {
		t.Fatalf("封存后最终复核应支持幂等重放: %#v %v", replayedReview, err)
	}
	batch, err := service.GetBatch(ctx, registration.BatchID)
	if err != nil || batch.Status != workflow.StatusArchived || batch.Experiment.Status != workflow.StatusReleased {
		t.Fatalf("复核后应封存放行结果: %#v %v", batch, err)
	}
	summary, err := service.VerifyEvidence(ctx, registration.BatchID)
	if err != nil || !summary.Verified || summary.ArchiveState != "sealed" || summary.RecordCount != 7 {
		t.Fatalf("证据摘要异常: %#v %v", summary, err)
	}
	archive, digest, verified, err := service.Archive(ctx, registration.BatchID)
	if err != nil || !verified || len(archive) == 0 || len(digest) != 64 {
		t.Fatalf("档案生成失败: verified=%v digest=%q err=%v", verified, digest, err)
	}
	archiveAgain, digestAgain, verifiedAgain, err := service.Archive(ctx, registration.BatchID)
	if err != nil || !verifiedAgain || digestAgain != digest || string(archiveAgain) != string(archive) {
		t.Fatalf("封存档案重复读取必须字节等价: %v", err)
	}
	_, metadata, checks, verifiedWrong, err := service.VerifyArchived(ctx, registration.BatchID, "wrong-digest")
	if err != nil || verifiedWrong || checks.ExpectedDigestMatches || metadata.Digest != digest {
		t.Fatalf("错误 expected_digest 应返回实际摘要和失败明细: %#v %#v %v", metadata, checks, err)
	}
	batch, err = service.GetBatch(ctx, registration.BatchID)
	if err != nil || batch.Decision.ArchiveDigest != digest {
		t.Fatalf("聚合中的最终决定应关联持久化档案摘要: %#v %v", batch.Decision, err)
	}
	if err := store.VerifyIntegrity(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRequestIDCannotBeReused(t *testing.T) {
	store, err := persistence.Open(filepath.Join(t.TempDir(), "reuse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := workflow.NewService(store, evidence.Builder{})
	now := time.Now().UTC()
	first := workflow.RegisterInput{RequestID: "same", BatchID: "B-1", CollectionSite: "A", CoreDepthM: 1, CollectedAt: now.Add(-time.Hour), Custodian: "C", StorageTemperatureC: -20, ContaminationBaseline: 1}
	if _, err := service.Register(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	first.Custodian = "changed"
	if _, err := service.Register(context.Background(), first); !errors.Is(err, workflow.ErrRequestReuse) {
		t.Fatalf("复用 request_id 应失败: %v", err)
	}
}

func TestRiskReassessmentRetainsHistoryAndRestrictions(t *testing.T) {
	store, err := persistence.Open(filepath.Join(t.TempDir(), "risk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := workflow.NewService(store, evidence.Builder{})
	now := time.Now().UTC()
	registration := workflow.RegisterInput{RequestID: "risk-register", BatchID: "B-RISK", CollectionSite: "A", CoreDepthM: 1, CollectedAt: now.Add(-time.Hour), Custodian: "custodian", StorageTemperatureC: -25, ContaminationBaseline: 1}
	if _, err := service.Register(context.Background(), registration); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AssessRisk(context.Background(), registration.BatchID, workflow.RiskCommand{RequestID: "risk-first", ExpectedRevision: 1, HandlingTransfers: 1, PackagingIntact: true, AssessorID: "assessor-1"}); err != nil {
		t.Fatal(err)
	}
	result, err := service.AssessRisk(context.Background(), registration.BatchID, workflow.RiskCommand{RequestID: "risk-second", ExpectedRevision: 2, HandlingTransfers: 4, VisibleFractures: 1, PackagingIntact: false, AssessorID: "assessor-2", Reason: "包装检查发现破损"})
	if err != nil || result.Event != "risk.reassessed" || result.Revision != 3 {
		t.Fatalf("复评失败: %#v %v", result, err)
	}
	batch, err := service.GetBatch(context.Background(), registration.BatchID)
	if err != nil || len(batch.RiskHistory) != 2 || batch.Risk.Level != "high" || len(batch.Risk.Restrictions) == 0 {
		t.Fatalf("复评历史或累计限制异常: %#v %v", batch, err)
	}
	if _, err := service.SubmitPlan(context.Background(), registration.BatchID, workflow.PlanCommand{RequestID: "blocked-plan", ExpectedRevision: 3, ExperimentID: "E", SubmittedBy: "operator"}); !errors.Is(err, workflow.ErrInvalidState) {
		t.Fatalf("高风险复评后必须阻止方案提交: %v", err)
	}
}

func TestExpiredReadinessIsPersistedBeforeFirstObservation(t *testing.T) {
	store, err := persistence.Open(filepath.Join(t.TempDir(), "readiness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := workflow.NewService(store, evidence.Builder{})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	registration := workflow.RegisterInput{RequestID: "gate-register", BatchID: "B-GATE", CollectionSite: "A", CoreDepthM: 1, CollectedAt: now.Add(-time.Hour), Custodian: "custodian", StorageTemperatureC: -25, ContaminationBaseline: 1}
	if _, err := service.Register(ctx, registration); err != nil {
		t.Fatal(err)
	}
	if _, err := service.AssessRisk(ctx, registration.BatchID, workflow.RiskCommand{RequestID: "gate-risk", ExpectedRevision: 1, PackagingIntact: true, AssessorID: "assessor"}); err != nil {
		t.Fatal(err)
	}
	plan := quality.PlanInput{ProtocolVersion: "1", WindowStart: now, WindowEnd: now.Add(2 * time.Hour), InstrumentSet: []string{"T-1"}, OperatorID: "operator", TargetTempC: 4, MaxDurationMin: 60, Controls: []string{"blank-control"}}
	if _, err := service.SubmitPlan(ctx, registration.BatchID, workflow.PlanCommand{RequestID: "gate-plan", ExpectedRevision: 2, ExperimentID: "E-GATE", Plan: plan, SubmittedBy: "operator"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DecidePlan(ctx, registration.BatchID, workflow.PlanDecisionCommand{RequestID: "gate-approve", ExpectedRevision: 3, Decision: "approve", ReviewerID: "supervisor", Notes: "批准"}); err != nil {
		t.Fatal(err)
	}
	evidenceInput := quality.ReadinessInput{CheckedAt: now, Calibrations: []quality.CalibrationEvidence{{InstrumentID: "T-1", CalibratedAt: now.Add(-time.Hour), ValidUntil: now.Add(30 * time.Minute), Certificate: "cert"}}, EnvironmentTempC: 18, EnvironmentRH: 30, CleanBenchParticle: 2, OperatorID: "operator", QualificationID: "qualification", QualificationUntil: now.Add(time.Hour)}
	if _, err := service.SubmitReadiness(ctx, registration.BatchID, workflow.ReadinessCommand{RequestID: "gate-open", ExpectedRevision: 4, Evidence: evidenceInput, SubmittedBy: "quality"}); err != nil {
		t.Fatal(err)
	}
	observation := workflow.Observation{ObservationID: "O-expired", Step: "start", RecordedAt: now.Add(40 * time.Minute), TemperatureC: 4, ContaminationPPB: 1}
	if _, err := service.RecordObservation(ctx, registration.BatchID, workflow.ObservationCommand{RequestID: "gate-expire", ExpectedRevision: 5, Observation: observation, RecordedBy: "operator"}); !errors.Is(err, workflow.ErrInvalidState) {
		t.Fatalf("过期门禁应拒绝观察: %v", err)
	}
	batch, err := service.GetBatch(ctx, registration.BatchID)
	if err != nil || batch.Revision != 6 || batch.Status != workflow.StatusPlanApproved || len(batch.Experiment.Observations) != 0 || len(batch.Experiment.ReadinessAttempts) != 2 || batch.Experiment.ReadinessGate.Open {
		t.Fatalf("门禁失效状态未正确持久化: %#v %v", batch, err)
	}
}
