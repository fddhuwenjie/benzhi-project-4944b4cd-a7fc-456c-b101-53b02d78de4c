package quality

import (
	"fmt"
	"math"
	"strings"
)

type AnomalyInput struct {
	Kind                 string  `json:"kind"`
	Description          string  `json:"description"`
	TemperatureC         float64 `json:"temperature_c"`
	ContaminationPPB     float64 `json:"contamination_ppb"`
	AffectedAliquots     int     `json:"affected_aliquots"`
	IntegrityCompromised bool    `json:"integrity_compromised"`
}

type AnomalyAssessment struct {
	Severity       string   `json:"severity"`
	RequiresPause  bool     `json:"requires_pause"`
	RequiresReject bool     `json:"requires_reject"`
	RequiredChecks []string `json:"required_checks"`
}

func ClassifyAnomaly(in AnomalyInput, baselinePPB float64) (AnomalyAssessment, error) {
	if strings.TrimSpace(in.Kind) == "" || strings.TrimSpace(in.Description) == "" {
		return AnomalyAssessment{}, fmt.Errorf("异常类型和描述不能为空")
	}
	if math.IsNaN(in.ContaminationPPB) || math.IsInf(in.ContaminationPPB, 0) || math.IsNaN(in.TemperatureC) || math.IsInf(in.TemperatureC, 0) || in.ContaminationPPB < 0 || in.AffectedAliquots < 0 {
		return AnomalyAssessment{}, fmt.Errorf("异常测量值无效")
	}
	result := AnomalyAssessment{Severity: "minor", RequiredChecks: []string{"记录复测结果"}}
	if in.TemperatureC > 15 || in.ContaminationPPB > baselinePPB+5 || in.AffectedAliquots > 1 {
		result.Severity = "major"
		result.RequiresPause = true
		result.RequiredChecks = []string{"隔离受影响分装", "完成空白对照复测", "质量人员验证纠正措施"}
	}
	if in.IntegrityCompromised || in.ContaminationPPB > baselinePPB+20 {
		result.Severity = "critical"
		result.RequiresPause = true
		result.RequiresReject = true
		result.RequiredChecks = []string{"隔离全部样品", "平台主管确认不可逆损伤"}
	}
	return result, nil
}

type CorrectiveActionInput struct {
	Action               string   `json:"action"`
	VerificationNotes    string   `json:"verification_notes"`
	PostContaminationPPB float64  `json:"post_contamination_ppb"`
	PostTemperatureC     float64  `json:"post_temperature_c"`
	CompletedChecks      []string `json:"completed_checks"`
	VerifiedBy           string   `json:"verified_by"`
}

type CorrectionResult struct {
	Effective bool     `json:"effective"`
	Findings  []string `json:"findings"`
}

func VerifyCorrection(in CorrectiveActionInput, anomaly AnomalyAssessment, baselinePPB float64, operatorID string) (CorrectionResult, error) {
	if strings.TrimSpace(in.Action) == "" || strings.TrimSpace(in.VerificationNotes) == "" || strings.TrimSpace(in.VerifiedBy) == "" {
		return CorrectionResult{}, fmt.Errorf("纠正措施、验证说明和验证人不能为空")
	}
	if in.VerifiedBy == operatorID {
		return CorrectionResult{Effective: false, Findings: []string{"纠正措施必须由非实验操作员验证"}}, nil
	}
	findings := make([]string, 0)
	for _, check := range anomaly.RequiredChecks {
		if !containsFold(in.CompletedChecks, check) {
			findings = append(findings, "未完成要求："+check)
		}
	}
	if in.PostContaminationPPB > baselinePPB+3 {
		findings = append(findings, "纠正后污染值仍超过恢复阈值")
	}
	if in.PostTemperatureC < -5 || in.PostTemperatureC > 12 {
		findings = append(findings, "纠正后温度未恢复到 -5 至 12 摄氏度")
	}
	if anomaly.RequiresReject {
		findings = append(findings, "关键异常不可恢复，只能进入拒绝复核")
	}
	if len(findings) == 0 {
		findings = append(findings, "必需检查及复测指标均达到恢复条件")
		return CorrectionResult{Effective: true, Findings: findings}, nil
	}
	return CorrectionResult{Effective: false, Findings: findings}, nil
}
