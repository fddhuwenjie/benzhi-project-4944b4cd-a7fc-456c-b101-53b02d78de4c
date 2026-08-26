package workflow

import (
	"context"
	"fmt"
	"strings"
	"time"

	"polar-thaw/internal/quality"
)

type PlanCommand struct {
	RequestID            string               `json:"request_id"`
	ExpectedRevision     int64                `json:"expected_revision"`
	ExperimentID         string               `json:"experiment_id"`
	Plan                 quality.PlanInput    `json:"plan"`
	SubmittedBy          string               `json:"submitted_by"`
	PreviousPlanRevision int                  `json:"previous_plan_revision,omitempty"`
	ItemResolutions      []PlanItemResolution `json:"item_resolutions,omitempty"`
}

func (s *Service) SubmitPlan(ctx context.Context, batchID string, in PlanCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if batch.Status != StatusRiskAssessed || batch.Risk == nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.ExperimentID) == "" || strings.TrimSpace(in.SubmittedBy) == "" {
			return "", "", nil, validation("experiment_id 和 submitted_by 不能为空")
		}
		if batch.Risk.Level == "high" {
			return "", "", nil, fmt.Errorf("%w: 高风险限制待平台主管确认：%s", ErrInvalidState, strings.Join(batch.Risk.Restrictions, "；"))
		}
		assessment, err := quality.ValidatePlan(in.Plan, *batch.Risk)
		if err != nil {
			return "", "", nil, validation(err.Error())
		}
		missingControls := quality.ControlsSatisfyConstraints(in.Plan.Controls, batch.Risk.Restrictions)
		if len(missingControls) > 0 {
			return "", "", nil, validation("方案缺少强制控制项：" + strings.Join(missingControls, "、"))
		}
		now := s.now()
		event := "plan.submitted"
		if batch.Experiment == nil {
			revision := PlanRevision{Revision: 1, Plan: in.Plan, Assessment: assessment, SubmittedBy: in.SubmittedBy, SubmittedAt: now, DifferenceSummary: []string{"初始方案"}}
			batch.Experiment = &ThawExperiment{ExperimentID: in.ExperimentID, BatchID: batch.BatchID, Plan: in.Plan, PlanAssessment: assessment, PlanRevisions: []PlanRevision{revision}, CurrentPlanRevision: 1, Observations: []Observation{}, Anomalies: []Anomaly{}, CorrectiveActions: []CorrectiveAction{}, ReadinessAttempts: []ReadinessAttempt{}, Status: StatusPlanSubmitted}
		} else {
			experiment := batch.Experiment
			if experiment.ExperimentID != in.ExperimentID {
				return "", "", nil, validation("修订方案必须沿用同一 experiment_id")
			}
			if in.PreviousPlanRevision != experiment.CurrentPlanRevision {
				return "", "", nil, fmt.Errorf("%w: previous_plan_revision 不是当前修订号", ErrConflict)
			}
			resolved := make(map[string]string, len(in.ItemResolutions))
			for _, resolution := range in.ItemResolutions {
				if strings.TrimSpace(resolution.Disposition) != "" {
					resolved[resolution.ItemID] = resolution.Disposition
				}
			}
			for _, item := range experiment.PendingPlanItems {
				if item.Required && strings.TrimSpace(resolved[item.ItemID]) == "" {
					return "", "", nil, validation("待处理事项未闭环：" + item.ItemID)
				}
			}
			differences := planDifferences(experiment.Plan, in.Plan)
			experiment.CurrentPlanRevision++
			revision := PlanRevision{Revision: experiment.CurrentPlanRevision, Plan: in.Plan, Assessment: assessment, SubmittedBy: in.SubmittedBy, SubmittedAt: now, DifferenceSummary: differences, ItemResolutions: append([]PlanItemResolution(nil), in.ItemResolutions...)}
			experiment.PlanRevisions = append(experiment.PlanRevisions, revision)
			experiment.Plan = in.Plan
			experiment.PlanAssessment = assessment
			experiment.PlanDecision = nil
			experiment.PendingPlanItems = nil
			event = "plan.revised"
		}
		batch.Status = StatusPlanSubmitted
		batch.Experiment.Status = StatusPlanSubmitted
		return event, in.SubmittedBy, batch.Experiment.PlanRevisions[len(batch.Experiment.PlanRevisions)-1], nil
	})
}

func planDifferences(previous, current quality.PlanInput) []string {
	changes := make([]string, 0)
	if previous.ProtocolVersion != current.ProtocolVersion {
		changes = append(changes, "protocol_version 已变更")
	}
	if !previous.WindowStart.Equal(current.WindowStart) || !previous.WindowEnd.Equal(current.WindowEnd) {
		changes = append(changes, "实验时间窗口已变更")
	}
	if previous.OperatorID != current.OperatorID {
		changes = append(changes, "operator_id 已变更")
	}
	if previous.TargetTempC != current.TargetTempC || previous.MaxDurationMin != current.MaxDurationMin {
		changes = append(changes, "温度或时长控制已变更")
	}
	if strings.Join(previous.InstrumentSet, "\x00") != strings.Join(current.InstrumentSet, "\x00") {
		changes = append(changes, "instrument_set 已变更")
	}
	if strings.Join(previous.Controls, "\x00") != strings.Join(current.Controls, "\x00") {
		changes = append(changes, "controls 已变更")
	}
	if len(changes) == 0 {
		changes = append(changes, "方案内容未变更，仅补充事项处置")
	}
	return changes
}

type PlanDecisionCommand struct {
	RequestID        string   `json:"request_id"`
	ExpectedRevision int64    `json:"expected_revision"`
	Decision         string   `json:"decision"`
	ReviewerID       string   `json:"reviewer_id"`
	Notes            string   `json:"notes"`
	Restrictions     []string `json:"restrictions"`
}

func (s *Service) DecidePlan(ctx context.Context, batchID string, in PlanDecisionCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if batch.Status != StatusPlanSubmitted || batch.Experiment == nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.ReviewerID) == "" || strings.TrimSpace(in.Notes) == "" || (in.Decision != "approve" && in.Decision != "return") {
			return "", "", nil, validation("方案决定、复核人和说明无效")
		}
		if in.ReviewerID == batch.Experiment.Plan.OperatorID {
			return "", "", nil, validation("方案审批人不能是实验操作员")
		}
		pending := make([]PendingPlanItem, 0)
		if in.Decision == "return" || !batch.Experiment.PlanAssessment.Valid {
			for index, finding := range append(append([]string(nil), batch.Experiment.PlanAssessment.Findings...), in.Restrictions...) {
				pending = append(pending, PendingPlanItem{ItemID: fmt.Sprintf("plan-%d-item-%d", batch.Experiment.CurrentPlanRevision, index+1), Description: finding, Required: true})
			}
			if len(pending) == 0 {
				pending = append(pending, PendingPlanItem{ItemID: fmt.Sprintf("plan-%d-item-1", batch.Experiment.CurrentPlanRevision), Description: in.Notes, Required: true})
			}
		}
		decision := PlanDecision{Decision: in.Decision, ReviewerID: in.ReviewerID, Notes: in.Notes, Restrictions: append(batch.Experiment.PlanAssessment.Constraints, in.Restrictions...), DecidedAt: s.now(), PlanRevision: batch.Experiment.CurrentPlanRevision, PendingItems: pending}
		batch.Experiment.PlanDecision = &decision
		for i := range batch.Experiment.PlanRevisions {
			if batch.Experiment.PlanRevisions[i].Revision == batch.Experiment.CurrentPlanRevision {
				batch.Experiment.PlanRevisions[i].Decision = &decision
			}
		}
		if in.Decision == "return" || !batch.Experiment.PlanAssessment.Valid {
			batch.Experiment.PendingPlanItems = pending
			batch.Status = StatusRiskAssessed
			batch.Experiment.Status = StatusRiskAssessed
			return "plan.returned", in.ReviewerID, decision, nil
		}
		batch.Status = StatusPlanApproved
		batch.Experiment.Status = StatusPlanApproved
		return "plan.approved", in.ReviewerID, decision, nil
	})
}

type ReadinessCommand struct {
	RequestID        string                 `json:"request_id"`
	ExpectedRevision int64                  `json:"expected_revision"`
	Evidence         quality.ReadinessInput `json:"evidence"`
	SubmittedBy      string                 `json:"submitted_by"`
	PreviousAttempt  int                    `json:"previous_attempt,omitempty"`
}

func (s *Service) SubmitReadiness(ctx context.Context, batchID string, in ReadinessCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if batch.Status != StatusPlanApproved || batch.Experiment == nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.SubmittedBy) == "" {
			return "", "", nil, validation("submitted_by 不能为空")
		}
		evidence := in.Evidence
		if len(batch.Experiment.ReadinessAttempts) > 0 {
			latest := batch.Experiment.ReadinessAttempts[len(batch.Experiment.ReadinessAttempts)-1]
			if in.PreviousAttempt != latest.Attempt {
				return "", "", nil, fmt.Errorf("%w: previous_attempt 不是最近门禁尝试", ErrConflict)
			}
			evidence = quality.MergeReadinessEvidence(latest.Evidence, in.Evidence)
		}
		gate, err := quality.EvaluateReadiness(evidence, batch.Experiment.Plan.InstrumentSet, batch.Experiment.Plan.OperatorID)
		if err != nil {
			return "", "", nil, validation("门禁证据无效: " + err.Error())
		}
		batch.Experiment.ReadinessGate = &gate
		attempt := ReadinessAttempt{Attempt: len(batch.Experiment.ReadinessAttempts) + 1, PreviousAttempt: in.PreviousAttempt, Evidence: evidence, Result: gate, CheckedAt: evidence.CheckedAt}
		batch.Experiment.ReadinessAttempts = append(batch.Experiment.ReadinessAttempts, attempt)
		batch.Experiment.CurrentReadinessEvidence = &evidence
		if gate.Open {
			batch.Status = StatusReady
			batch.Experiment.Status = StatusReady
			return "readiness.opened", in.SubmittedBy, attempt, nil
		}
		return "readiness.denied", in.SubmittedBy, attempt, nil
	})
}

var _ = time.Time{}
