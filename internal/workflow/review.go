package workflow

import (
	"context"
	"fmt"
	"strings"
)

type ReviewCommand struct {
	RequestID        string   `json:"request_id"`
	ExpectedRevision int64    `json:"expected_revision"`
	Decision         string   `json:"decision"`
	ReviewerID       string   `json:"reviewer_id"`
	Opinion          string   `json:"opinion"`
	Signature        string   `json:"signature"`
	ChecklistDigest  string   `json:"checklist_digest,omitempty"`
	BasisChainHead   string   `json:"basis_chain_head,omitempty"`
	Reasons          []string `json:"reasons,omitempty"`
}

func (s *Service) Review(ctx context.Context, batchID string, in ReviewCommand) (CommandResponse, error) {
	if response, found, err := s.replayCommand(ctx, in.RequestID, in); err != nil || found {
		return response, err
	}
	current, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return CommandResponse{}, err
	}
	preflight := current.ReviewPreflight
	if preflight == nil {
		return CommandResponse{}, fmt.Errorf("生成复核预检失败")
	}
	checklistDigest := in.ChecklistDigest
	if checklistDigest == "" {
		checklistDigest = preflight.ChecklistDigest
	}
	basisChainHead := in.BasisChainHead
	if basisChainHead == "" {
		basisChainHead = preflight.ChainHead
	}
	if checklistDigest != preflight.ChecklistDigest || basisChainHead != preflight.ChainHead || in.ExpectedRevision != preflight.BatchRevision {
		return CommandResponse{}, fmt.Errorf("%w: 复核依据已变化，请重新获取预检清单", ErrConflict)
	}
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if batch.Experiment == nil || batch.Experiment.ReadinessGate == nil || !batch.Experiment.ReadinessGate.Open {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.ReviewerID) == "" || strings.TrimSpace(in.Opinion) == "" || strings.TrimSpace(in.Signature) == "" || (in.Decision != "release" && in.Decision != "reject") {
			return "", "", nil, validation("复核决定、复核人、意见和签名不能为空")
		}
		if in.ReviewerID == batch.Experiment.Plan.OperatorID || (batch.Experiment.PlanDecision != nil && in.ReviewerID == batch.Experiment.PlanDecision.ReviewerID) {
			return "", "", nil, validation("独立复核员不能是操作员或方案审批人")
		}
		if in.Decision == "release" {
			if batch.Status != StatusCompleted {
				return "", "", nil, ErrInvalidState
			}
			if len(preflight.BlockingItems) > 0 {
				return "", "", nil, validation("复核预检存在阻断项：" + strings.Join(preflight.BlockingItems, "、"))
			}
			batch.Experiment.Status = StatusReleased
		} else {
			if !allowed(batch.Status, StatusPaused, StatusCompleted) {
				return "", "", nil, ErrInvalidState
			}
			if len(in.Reasons) == 0 {
				return "", "", nil, validation("reject 必须选择至少一个结构化 reasons")
			}
			for _, reason := range in.Reasons {
				if strings.TrimSpace(reason) == "" {
					return "", "", nil, validation("拒绝原因不能为空")
				}
			}
			batch.Experiment.Status = StatusRejected
		}
		decision := ReviewDecision{Decision: in.Decision, ReviewerID: in.ReviewerID, Opinion: in.Opinion, Signature: in.Signature, DecidedAt: s.now(), PreflightDigest: checklistDigest, BasisRevision: in.ExpectedRevision, BasisChainHead: basisChainHead, Reasons: append([]string(nil), in.Reasons...)}
		batch.Decision = &decision
		batch.Status = StatusArchived
		return "review." + in.Decision, in.ReviewerID, decision, nil
	})
}
