package quality

import (
	"fmt"
	"math"
	"strings"
)

type RiskInput struct {
	BaselinePPB       float64 `json:"baseline_ppb"`
	StorageTempC      float64 `json:"storage_temperature_c"`
	HandlingTransfers int     `json:"handling_transfers"`
	VisibleFractures  int     `json:"visible_fractures"`
	PackagingIntact   bool    `json:"packaging_intact"`
}

type RiskResult struct {
	Level        string   `json:"level"`
	Score        int      `json:"score"`
	Reasons      []string `json:"reasons"`
	Restrictions []string `json:"restrictions"`
	Approved     bool     `json:"approved"`
}

func MergeRestrictions(history []RiskResult, latest RiskResult) RiskResult {
	values := append([]string(nil), latest.Restrictions...)
	for _, previous := range history {
		values = append(values, previous.Restrictions...)
	}
	latest.Restrictions = uniqueStrings(values)
	return latest
}

func AssessRisk(in RiskInput) (RiskResult, error) {
	if math.IsNaN(in.BaselinePPB) || in.BaselinePPB < 0 {
		return RiskResult{}, fmt.Errorf("污染基线必须是非负数")
	}
	if in.StorageTempC < -80 || in.StorageTempC > 0 {
		return RiskResult{}, fmt.Errorf("存储温度超出可评估范围")
	}
	if in.HandlingTransfers < 0 || in.VisibleFractures < 0 {
		return RiskResult{}, fmt.Errorf("转运和裂隙计数不能为负数")
	}
	score := 0
	reasons := make([]string, 0, 5)
	restrictions := make([]string, 0, 3)
	if in.BaselinePPB >= 10 {
		score += 4
		reasons = append(reasons, "污染基线达到高风险阈值")
	} else if in.BaselinePPB >= 3 {
		score += 2
		reasons = append(reasons, "污染基线高于洁净参考值")
	}
	if in.StorageTempC > -15 {
		score += 3
		reasons = append(reasons, "存储温度存在显著升温暴露")
	} else if in.StorageTempC > -20 {
		score++
		reasons = append(reasons, "存储温度接近控制上限")
	}
	if in.HandlingTransfers > 3 {
		score += 2
		reasons = append(reasons, "转运次数增加交叉污染概率")
	}
	if in.VisibleFractures > 0 {
		score += minInt(in.VisibleFractures, 3)
		reasons = append(reasons, "可见裂隙增加样品损伤风险")
	}
	if !in.PackagingIntact {
		score += 4
		reasons = append(reasons, "包装完整性失效")
	}
	level := "low"
	approved := true
	if score >= 7 {
		level = "high"
		approved = false
		restrictions = append(restrictions, "必须隔离批次并由平台主管复核")
	} else if score >= 3 {
		level = "medium"
		restrictions = append(restrictions, "使用独立洁净台并增加空白对照")
	}
	if in.VisibleFractures > 0 {
		restrictions = append(restrictions, "采用低扰动分装并记录裂隙段")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "基线、温度和包装均处于低风险范围")
	}
	return RiskResult{Level: level, Score: score, Reasons: reasons, Restrictions: uniqueStrings(restrictions), Approved: approved}, nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
