package quality

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type PlanInput struct {
	ProtocolVersion     string    `json:"protocol_version"`
	WindowStart         time.Time `json:"window_start"`
	WindowEnd           time.Time `json:"window_end"`
	InstrumentSet       []string  `json:"instrument_set"`
	OperatorID          string    `json:"operator_id"`
	TargetTempC         float64   `json:"target_temperature_c"`
	MaxDurationMin      int       `json:"max_duration_minutes"`
	Controls            []string  `json:"controls"`
	SamplingIntervalMin int       `json:"sampling_interval_minutes,omitempty"`
}

func ControlsSatisfyConstraints(controls, constraints []string) []string {
	missing := make([]string, 0)
	for _, constraint := range constraints {
		lower := strings.ToLower(constraint)
		if strings.Contains(lower, "空白对照") && !containsFold(controls, "blank-control") {
			missing = append(missing, "blank-control")
		}
		if strings.Contains(lower, "低扰动") && !containsFold(controls, "low-disturbance") {
			missing = append(missing, "low-disturbance")
		}
		if strings.Contains(lower, "独立洁净台") && !containsFold(controls, "independent-clean-bench") {
			missing = append(missing, "independent-clean-bench")
		}
	}
	return uniqueStrings(missing)
}

type PlanAssessment struct {
	Valid       bool     `json:"valid"`
	Findings    []string `json:"findings"`
	Constraints []string `json:"constraints"`
}

func ValidatePlan(in PlanInput, risk RiskResult) (PlanAssessment, error) {
	if strings.TrimSpace(in.ProtocolVersion) == "" || strings.TrimSpace(in.OperatorID) == "" {
		return PlanAssessment{}, fmt.Errorf("protocol_version 和 operator_id 不能为空")
	}
	if in.WindowStart.IsZero() || !in.WindowEnd.After(in.WindowStart) {
		return PlanAssessment{}, fmt.Errorf("实验时间窗口无效")
	}
	if in.WindowEnd.Sub(in.WindowStart) > 24*time.Hour {
		return PlanAssessment{}, fmt.Errorf("实验时间窗口不能超过 24 小时")
	}
	if len(uniqueStrings(in.InstrumentSet)) == 0 {
		return PlanAssessment{}, fmt.Errorf("instrument_set 不能为空")
	}
	if math.IsNaN(in.TargetTempC) || math.IsInf(in.TargetTempC, 0) || in.TargetTempC < -5 || in.TargetTempC > 25 {
		return PlanAssessment{}, fmt.Errorf("目标温度必须在 -5 至 25 摄氏度之间")
	}
	if in.MaxDurationMin < 1 || in.MaxDurationMin > 1440 {
		return PlanAssessment{}, fmt.Errorf("最大时长必须在 1 至 1440 分钟之间")
	}
	findings := []string{"方案时间窗口、设备集合和温度目标格式有效"}
	constraints := append([]string(nil), risk.Restrictions...)
	if risk.Level == "medium" && !containsFold(in.Controls, "blank-control") {
		findings = append(findings, "中风险批次缺少 blank-control")
		return PlanAssessment{Valid: false, Findings: findings, Constraints: uniqueStrings(constraints)}, nil
	}
	if in.TargetTempC > 10 {
		constraints = append(constraints, "目标温度高于 10 摄氏度时每 5 分钟采样")
	}
	if risk.Level == "high" {
		findings = append(findings, "高风险批次不能直接进入方案审批")
		return PlanAssessment{Valid: false, Findings: findings, Constraints: uniqueStrings(constraints)}, nil
	}
	return PlanAssessment{Valid: true, Findings: findings, Constraints: uniqueStrings(constraints)}, nil
}

func containsFold(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), wanted) {
			return true
		}
	}
	return false
}
