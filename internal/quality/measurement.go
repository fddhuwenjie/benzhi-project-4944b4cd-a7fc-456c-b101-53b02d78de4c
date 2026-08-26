package quality

import (
	"fmt"
	"math"
)

type MeasurementInput struct {
	ElapsedMinutes   int     `json:"elapsed_minutes"`
	TemperatureC     float64 `json:"temperature_c"`
	ContaminationPPB float64 `json:"contamination_ppb"`
	BaselinePPB      float64 `json:"baseline_ppb"`
	TargetTempC      float64 `json:"target_temperature_c"`
	MaxDurationMin   int     `json:"max_duration_minutes"`
	AliquotCount     int     `json:"aliquot_count"`
	TotalVolumeML    float64 `json:"total_volume_ml"`
	Final            bool    `json:"final"`
}

type ObservationAssessment struct {
	WithinControl      bool     `json:"within_control"`
	RequiresAnomaly    bool     `json:"requires_anomaly"`
	CanComplete        bool     `json:"can_complete"`
	TemperatureDelta   float64  `json:"temperature_delta_c"`
	ContaminationDelta float64  `json:"contamination_delta_ppb"`
	Findings           []string `json:"findings"`
}

func EvaluateMeasurement(in MeasurementInput) (ObservationAssessment, error) {
	if in.ElapsedMinutes < 0 || in.MaxDurationMin < 1 || in.AliquotCount < 0 || in.TotalVolumeML < 0 {
		return ObservationAssessment{}, fmt.Errorf("测量时长、分装数量或体积无效")
	}
	if math.IsNaN(in.TemperatureC) || math.IsInf(in.TemperatureC, 0) || math.IsNaN(in.ContaminationPPB) || math.IsInf(in.ContaminationPPB, 0) {
		return ObservationAssessment{}, fmt.Errorf("测量温度或污染值不是有限数")
	}
	if in.ContaminationPPB < 0 || in.BaselinePPB < 0 {
		return ObservationAssessment{}, fmt.Errorf("污染测量值不能为负数")
	}
	temperatureDelta := math.Abs(in.TemperatureC - in.TargetTempC)
	contaminationDelta := in.ContaminationPPB - in.BaselinePPB
	result := ObservationAssessment{WithinControl: true, CanComplete: true, TemperatureDelta: round3(temperatureDelta), ContaminationDelta: round3(contaminationDelta), Findings: make([]string, 0, 4)}
	if in.ElapsedMinutes > in.MaxDurationMin {
		result.WithinControl = false
		result.RequiresAnomaly = true
		result.CanComplete = false
		result.Findings = append(result.Findings, "解冻时长超过方案上限")
	}
	if temperatureDelta > 3 {
		result.WithinControl = false
		result.RequiresAnomaly = true
		result.CanComplete = false
		result.Findings = append(result.Findings, "样品温度偏离方案目标超过 3 摄氏度")
	} else if temperatureDelta > 1.5 {
		result.Findings = append(result.Findings, "样品温度接近控制偏差上限")
	}
	if contaminationDelta > 5 {
		result.WithinControl = false
		result.RequiresAnomaly = true
		result.CanComplete = false
		result.Findings = append(result.Findings, "污染测量相对冻结基线上升超过 5 ppb")
	} else if contaminationDelta > 2 {
		result.Findings = append(result.Findings, "污染测量相对基线出现可观察上升")
	}
	if in.Final && (in.AliquotCount == 0 || in.TotalVolumeML <= 0) {
		result.WithinControl = false
		result.CanComplete = false
		result.Findings = append(result.Findings, "最终观察必须包含至少一个有效分装")
	}
	if len(result.Findings) == 0 {
		result.Findings = append(result.Findings, "时间、温度、污染和分装指标均处于控制范围")
	}
	return result, nil
}

func round3(value float64) float64 {
	return math.Round(value*1000) / 1000
}
