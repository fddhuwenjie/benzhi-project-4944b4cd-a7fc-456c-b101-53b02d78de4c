package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
)

func (s *Service) buildPreflight(ctx context.Context, batch IceCoreBatch) (ReviewPreflight, error) {
	records, err := s.store.Evidence(ctx, batch.BatchID)
	if err != nil {
		return ReviewPreflight{}, err
	}
	head := ""
	if len(records) > 0 {
		head = records[len(records)-1].RecordDigest
	}
	items := []PreflightItem{
		{Code: "frozen_baseline", Passed: batch.BaselineVerification.Valid && len(batch.FrozenBaselineDigest) == 64, Detail: "冻结基线已核验并固定摘要"},
		{Code: "risk_restrictions", Passed: batch.Risk != nil && batch.Risk.Level != "high", Detail: "风险已评估且不存在平台主管确认联锁"},
		{Code: "effective_plan", Passed: batch.Experiment != nil && batch.Experiment.PlanDecision != nil && batch.Experiment.PlanDecision.Decision == "approve", Detail: "当前方案修订已经审批"},
		{Code: "readiness_gate", Passed: batch.Experiment != nil && batch.Experiment.ReadinessGate != nil && batch.Experiment.ReadinessGate.Open, Detail: "开工门禁证据有效"},
		{Code: "final_measurement", Passed: batch.Experiment != nil && len(batch.Experiment.Observations) > 0 && batch.Experiment.Observations[len(batch.Experiment.Observations)-1].Final, Detail: "最终测量已经记录"},
		{Code: "volume_conservation", Passed: batch.Experiment != nil && (batch.Experiment.ExecutionSummary.AvailableVolumeML == 0 || math.Abs(batch.Experiment.ExecutionSummary.UnexplainedLossML) <= 0.01), Detail: "分装、过程损耗与可用体积守恒"},
		{Code: "anomaly_closure", Passed: batch.Experiment != nil && batch.Experiment.AnomalySummary.OpenCount == 0 && len(batch.Experiment.AnomalySummary.RejectInterlockReasons) == 0, Detail: "异常全部闭环且无拒绝联锁"},
	}
	blocking := make([]string, 0)
	for _, item := range items {
		if !item.Passed {
			blocking = append(blocking, item.Code)
		}
	}
	preflight := ReviewPreflight{BatchRevision: batch.Revision, ChainHead: head, Items: items, BlockingItems: blocking}
	payload, err := json.Marshal(struct {
		Revision  int64           `json:"batch_revision"`
		ChainHead string          `json:"chain_head"`
		Items     []PreflightItem `json:"items"`
	}{batch.Revision, head, items})
	if err != nil {
		return ReviewPreflight{}, fmt.Errorf("生成复核预检摘要: %w", err)
	}
	digest := sha256.Sum256(payload)
	preflight.ChecklistDigest = hex.EncodeToString(digest[:])
	return preflight, nil
}
