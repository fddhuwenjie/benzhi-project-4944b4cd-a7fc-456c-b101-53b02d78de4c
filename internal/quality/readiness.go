package quality

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type CalibrationEvidence struct {
	InstrumentID string    `json:"instrument_id"`
	CalibratedAt time.Time `json:"calibrated_at"`
	ValidUntil   time.Time `json:"valid_until"`
	Certificate  string    `json:"certificate"`
}

type ReadinessInput struct {
	CheckedAt          time.Time             `json:"checked_at"`
	Calibrations       []CalibrationEvidence `json:"calibrations"`
	EnvironmentTempC   float64               `json:"environment_temperature_c"`
	EnvironmentRH      float64               `json:"environment_humidity_percent"`
	CleanBenchParticle int                   `json:"clean_bench_particles"`
	OperatorID         string                `json:"operator_id"`
	QualificationID    string                `json:"qualification_id"`
	QualificationUntil time.Time             `json:"qualification_valid_until"`
}

type GateResult struct {
	Open               bool      `json:"open"`
	Checks             []string  `json:"checks"`
	Failures           []string  `json:"failures"`
	EvidenceValidUntil time.Time `json:"evidence_valid_until,omitempty"`
}

func EvaluateReadiness(in ReadinessInput, instruments []string, operatorID string) (GateResult, error) {
	if in.CheckedAt.IsZero() {
		return GateResult{}, fmt.Errorf("checked_at 不能为空")
	}
	if math.IsNaN(in.EnvironmentTempC) || math.IsInf(in.EnvironmentTempC, 0) || math.IsNaN(in.EnvironmentRH) || math.IsInf(in.EnvironmentRH, 0) {
		return GateResult{}, fmt.Errorf("环境读数不是有效数字")
	}
	checks := make([]string, 0, len(instruments)+4)
	failures := make([]string, 0)
	calibrations := make(map[string]CalibrationEvidence, len(in.Calibrations))
	validUntil := in.QualificationUntil
	for _, calibration := range in.Calibrations {
		id := strings.TrimSpace(calibration.InstrumentID)
		if _, duplicate := calibrations[id]; duplicate {
			return GateResult{}, fmt.Errorf("instrument_id %s 的校准证据重复", id)
		}
		if calibration.ValidUntil.Before(calibration.CalibratedAt) {
			return GateResult{}, fmt.Errorf("仪器 %s 的证书有效期早于校准时间", id)
		}
		known := false
		for _, planned := range instruments {
			if strings.TrimSpace(planned) == id {
				known = true
				break
			}
		}
		if !known {
			return GateResult{}, fmt.Errorf("仪器 %s 不在方案设备集合中", id)
		}
		calibrations[id] = calibration
		if validUntil.IsZero() || calibration.ValidUntil.Before(validUntil) {
			validUntil = calibration.ValidUntil
		}
	}
	for _, instrument := range uniqueStrings(instruments) {
		calibration, ok := calibrations[instrument]
		if !ok {
			failures = append(failures, "缺少仪器 "+instrument+" 的校准证据")
			continue
		}
		if strings.TrimSpace(calibration.Certificate) == "" || calibration.CalibratedAt.After(in.CheckedAt) || calibration.ValidUntil.Before(in.CheckedAt) {
			failures = append(failures, "仪器 "+instrument+" 的校准证据无效")
			continue
		}
		checks = append(checks, "仪器 "+instrument+" 校准有效")
	}
	if in.EnvironmentTempC < 15 || in.EnvironmentTempC > 22 {
		failures = append(failures, "环境温度超出 15 至 22 摄氏度范围")
	} else {
		checks = append(checks, "环境温度符合要求")
	}
	if in.EnvironmentRH < 20 || in.EnvironmentRH > 55 {
		failures = append(failures, "环境湿度超出 20% 至 55% 范围")
	} else {
		checks = append(checks, "环境湿度符合要求")
	}
	if in.CleanBenchParticle < 0 || in.CleanBenchParticle > 100 {
		failures = append(failures, "洁净台粒子计数超过 100")
	} else {
		checks = append(checks, "洁净台粒子计数符合要求")
	}
	if strings.TrimSpace(in.OperatorID) == "" || in.OperatorID != operatorID || strings.TrimSpace(in.QualificationID) == "" || in.QualificationUntil.Before(in.CheckedAt) {
		failures = append(failures, "操作员身份或资质无效")
	} else {
		checks = append(checks, "操作员资质有效")
	}
	return GateResult{Open: len(failures) == 0, Checks: checks, Failures: failures, EvidenceValidUntil: validUntil}, nil
}

func MergeReadinessEvidence(previous, incremental ReadinessInput) ReadinessInput {
	merged := previous
	if !incremental.CheckedAt.IsZero() {
		merged.CheckedAt = incremental.CheckedAt
	}
	byID := make(map[string]CalibrationEvidence)
	for _, item := range previous.Calibrations {
		byID[strings.TrimSpace(item.InstrumentID)] = item
	}
	for _, item := range incremental.Calibrations {
		byID[strings.TrimSpace(item.InstrumentID)] = item
	}
	merged.Calibrations = merged.Calibrations[:0]
	for _, item := range byID {
		merged.Calibrations = append(merged.Calibrations, item)
	}
	if incremental.EnvironmentTempC != 0 {
		merged.EnvironmentTempC = incremental.EnvironmentTempC
	}
	if incremental.EnvironmentRH != 0 {
		merged.EnvironmentRH = incremental.EnvironmentRH
	}
	if incremental.CleanBenchParticle != 0 {
		merged.CleanBenchParticle = incremental.CleanBenchParticle
	}
	if incremental.OperatorID != "" {
		merged.OperatorID = incremental.OperatorID
	}
	if incremental.QualificationID != "" {
		merged.QualificationID = incremental.QualificationID
	}
	if !incremental.QualificationUntil.IsZero() {
		merged.QualificationUntil = incremental.QualificationUntil
	}
	return merged
}

func RevalidateReadiness(in ReadinessInput, instruments []string, operatorID string, at time.Time) (GateResult, error) {
	if at.Before(in.CheckedAt) {
		return GateResult{}, fmt.Errorf("观察记录时间早于门禁核验时间")
	}
	check := in
	check.CheckedAt = at
	result, err := EvaluateReadiness(check, instruments, operatorID)
	if err != nil {
		return result, err
	}
	if at.Sub(in.CheckedAt) > 2*time.Hour {
		result.Open = false
		result.Failures = append(result.Failures, "最新环境检查已超过 2 小时时效")
	}
	return result, nil
}
