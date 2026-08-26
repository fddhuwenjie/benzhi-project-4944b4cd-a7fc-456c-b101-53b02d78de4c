package quality

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

const frozenTemperatureLimitC = -20.0
const maximumReadingGap = 30 * time.Minute

type TemperatureReading struct {
	RecordedAt   time.Time `json:"recorded_at"`
	TemperatureC float64   `json:"temperature_c"`
}

type BlankControl struct {
	ControlID   string  `json:"control_id"`
	MeasuredPPB float64 `json:"measured_ppb"`
	Valid       bool    `json:"valid"`
}

type BaselineInput struct {
	CollectionID        string               `json:"collection_id"`
	CollectionSite      string               `json:"collection_site"`
	CollectedAt         time.Time            `json:"collected_at"`
	HandedOverAt        time.Time            `json:"handed_over_at"`
	TemperatureReadings []TemperatureReading `json:"temperature_readings"`
	BlankControl        BlankControl         `json:"contamination_blank_control"`
	ContaminationPPB    float64              `json:"contamination_baseline_ppb"`
}

type ColdChainStatistics struct {
	MinimumC             float64 `json:"minimum_c"`
	MaximumC             float64 `json:"maximum_c"`
	ExcursionDurationMin int     `json:"excursion_duration_minutes"`
	MaximumReadingGapMin int     `json:"maximum_reading_gap_minutes"`
	ReadingCount         int     `json:"reading_count"`
}

type BaselineVerification struct {
	Valid       bool                `json:"valid"`
	Conclusions []string            `json:"conclusions"`
	Failures    []string            `json:"failures"`
	Statistics  ColdChainStatistics `json:"cold_chain_statistics"`
	Digest      string              `json:"frozen_digest,omitempty"`
}

func VerifyAndDigestBaseline(in BaselineInput) (BaselineVerification, error) {
	failures := make([]string, 0)
	if strings.TrimSpace(in.CollectionID) == "" {
		failures = append(failures, "collection_id 不能为空")
	}
	if in.CollectedAt.IsZero() || in.HandedOverAt.IsZero() || !in.CollectedAt.Before(in.HandedOverAt) {
		failures = append(failures, "collected_at 必须早于 handed_over_at")
	}
	if math.IsNaN(in.ContaminationPPB) || math.IsInf(in.ContaminationPPB, 0) || in.ContaminationPPB < 0 {
		failures = append(failures, "contamination_baseline_ppb 必须是有限非负数")
	}
	if strings.TrimSpace(in.BlankControl.ControlID) == "" || !in.BlankControl.Valid || math.IsNaN(in.BlankControl.MeasuredPPB) || math.IsInf(in.BlankControl.MeasuredPPB, 0) || in.BlankControl.MeasuredPPB < 0 {
		failures = append(failures, "污染空白对照无效")
	}
	stats := ColdChainStatistics{ReadingCount: len(in.TemperatureReadings)}
	if len(in.TemperatureReadings) == 0 {
		failures = append(failures, "temperature_readings 不能为空")
	} else {
		stats.MinimumC = in.TemperatureReadings[0].TemperatureC
		stats.MaximumC = in.TemperatureReadings[0].TemperatureC
		for i, reading := range in.TemperatureReadings {
			if reading.RecordedAt.IsZero() || reading.RecordedAt.Before(in.CollectedAt) || reading.RecordedAt.After(in.HandedOverAt) {
				failures = append(failures, fmt.Sprintf("temperature_readings[%d].recorded_at 超出交接区间", i))
			}
			if math.IsNaN(reading.TemperatureC) || math.IsInf(reading.TemperatureC, 0) {
				failures = append(failures, fmt.Sprintf("temperature_readings[%d].temperature_c 必须是有限数", i))
				continue
			}
			stats.MinimumC = math.Min(stats.MinimumC, reading.TemperatureC)
			stats.MaximumC = math.Max(stats.MaximumC, reading.TemperatureC)
			if i > 0 {
				previous := in.TemperatureReadings[i-1]
				if !reading.RecordedAt.After(previous.RecordedAt) {
					failures = append(failures, fmt.Sprintf("temperature_readings[%d].recorded_at 必须单调递增", i))
					continue
				}
				gap := reading.RecordedAt.Sub(previous.RecordedAt)
				gapMinutes := int(math.Ceil(gap.Minutes()))
				if gapMinutes > stats.MaximumReadingGapMin {
					stats.MaximumReadingGapMin = gapMinutes
				}
				if gap > maximumReadingGap {
					failures = append(failures, fmt.Sprintf("temperature_readings[%d] 前存在 %d 分钟缺测区间", i, gapMinutes))
				}
				if previous.TemperatureC > frozenTemperatureLimitC || reading.TemperatureC > frozenTemperatureLimitC {
					stats.ExcursionDurationMin += gapMinutes
				}
			}
		}
		firstGap := in.TemperatureReadings[0].RecordedAt.Sub(in.CollectedAt)
		lastGap := in.HandedOverAt.Sub(in.TemperatureReadings[len(in.TemperatureReadings)-1].RecordedAt)
		if firstGap > maximumReadingGap {
			failures = append(failures, "采集后首条温度读数前存在缺测区间")
		}
		if lastGap > maximumReadingGap {
			failures = append(failures, "末条温度读数后至交接存在缺测区间")
		}
		if stats.MaximumC > frozenTemperatureLimitC {
			failures = append(failures, fmt.Sprintf("冷链温度超过 %.0f 摄氏度上限", frozenTemperatureLimitC))
		}
	}
	result := BaselineVerification{Valid: len(failures) == 0, Failures: failures, Statistics: stats}
	if !result.Valid {
		return result, nil
	}
	result.Conclusions = []string{"来源时间关系有效", "冷链读数连续且未超限", "污染空白对照有效"}
	canonical := struct {
		CollectionID   string               `json:"collection_id"`
		CollectionSite string               `json:"collection_site"`
		CollectedAt    string               `json:"collected_at"`
		HandedOverAt   string               `json:"handed_over_at"`
		Readings       []TemperatureReading `json:"temperature_readings"`
		Blank          BlankControl         `json:"contamination_blank_control"`
		Baseline       float64              `json:"contamination_baseline_ppb"`
	}{strings.TrimSpace(in.CollectionID), strings.TrimSpace(in.CollectionSite), in.CollectedAt.UTC().Format(time.RFC3339Nano), in.HandedOverAt.UTC().Format(time.RFC3339Nano), in.TemperatureReadings, in.BlankControl, in.ContaminationPPB}
	payload, err := json.Marshal(canonical)
	if err != nil {
		return BaselineVerification{}, err
	}
	digest := sha256.Sum256(payload)
	result.Digest = hex.EncodeToString(digest[:])
	return result, nil
}
