package quality

import (
	"testing"
	"time"
)

func TestAssessRiskLevels(t *testing.T) {
	low, err := AssessRisk(RiskInput{BaselinePPB: 1, StorageTempC: -25, HandlingTransfers: 1, PackagingIntact: true})
	if err != nil || low.Level != "low" || !low.Approved {
		t.Fatalf("低风险判定异常: %#v, %v", low, err)
	}
	high, err := AssessRisk(RiskInput{BaselinePPB: 12, StorageTempC: -10, HandlingTransfers: 5, VisibleFractures: 2, PackagingIntact: false})
	if err != nil || high.Level != "high" || high.Approved {
		t.Fatalf("高风险判定异常: %#v, %v", high, err)
	}
}

func TestReadinessRequiresEveryCalibration(t *testing.T) {
	now := time.Now().UTC()
	result, err := EvaluateReadiness(ReadinessInput{CheckedAt: now, Calibrations: []CalibrationEvidence{{InstrumentID: "A", CalibratedAt: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Certificate: "cert"}}, EnvironmentTempC: 18, EnvironmentRH: 30, CleanBenchParticle: 2, OperatorID: "operator", QualificationID: "qualification", QualificationUntil: now.Add(time.Hour)}, []string{"A", "B"}, "operator")
	if err != nil {
		t.Fatal(err)
	}
	if result.Open || len(result.Failures) != 1 {
		t.Fatalf("缺少校准时门禁不应开启: %#v", result)
	}
}

func TestCorrectionMustBeIndependentlyVerified(t *testing.T) {
	anomaly := AnomalyAssessment{Severity: "major", RequiresPause: true}
	result, err := VerifyCorrection(CorrectiveActionInput{Action: "重新清洁", VerificationNotes: "复测", PostContaminationPPB: 1, PostTemperatureC: 4, VerifiedBy: "operator"}, anomaly, 1, "operator")
	if err != nil {
		t.Fatal(err)
	}
	if result.Effective {
		t.Fatal("操作员自行验证不应有效")
	}
}

func TestMeasurementDeviationRequiresAnomaly(t *testing.T) {
	result, err := EvaluateMeasurement(MeasurementInput{ElapsedMinutes: 20, TemperatureC: 9, ContaminationPPB: 8, BaselinePPB: 1, TargetTempC: 4, MaxDurationMin: 60, AliquotCount: 1, TotalVolumeML: 10})
	if err != nil {
		t.Fatal(err)
	}
	if result.WithinControl || !result.RequiresAnomaly || result.CanComplete {
		t.Fatalf("超限测量应要求异常处置: %#v", result)
	}
}

func TestBaselineVerificationDigestAndFailures(t *testing.T) {
	collected := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	handedOver := collected.Add(20 * time.Minute)
	input := BaselineInput{CollectionID: "COL-1", CollectionSite: "Dome-A", CollectedAt: collected, HandedOverAt: handedOver, TemperatureReadings: []TemperatureReading{{RecordedAt: collected, TemperatureC: -25}, {RecordedAt: collected.Add(10 * time.Minute), TemperatureC: -24}, {RecordedAt: handedOver, TemperatureC: -23}}, BlankControl: BlankControl{ControlID: "BLANK-1", MeasuredPPB: 0.1, Valid: true}, ContaminationPPB: 1}
	first, err := VerifyAndDigestBaseline(input)
	if err != nil || !first.Valid || len(first.Digest) != 64 {
		t.Fatalf("合格基线应生成摘要: %#v %v", first, err)
	}
	second, err := VerifyAndDigestBaseline(input)
	if err != nil || second.Digest != first.Digest {
		t.Fatalf("相同规范化证据的摘要必须稳定: %#v %v", second, err)
	}
	input.TemperatureReadings[1].RecordedAt = collected.Add(-time.Minute)
	invalid, err := VerifyAndDigestBaseline(input)
	if err != nil || invalid.Valid || len(invalid.Failures) == 0 || invalid.Digest != "" {
		t.Fatalf("乱序冷链不得冻结摘要: %#v %v", invalid, err)
	}
}

func TestReadinessRevalidationExpiresAtObservation(t *testing.T) {
	checkedAt := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	input := ReadinessInput{CheckedAt: checkedAt, Calibrations: []CalibrationEvidence{{InstrumentID: "T-1", CalibratedAt: checkedAt.Add(-time.Hour), ValidUntil: checkedAt.Add(30 * time.Minute), Certificate: "cert"}}, EnvironmentTempC: 18, EnvironmentRH: 30, CleanBenchParticle: 2, OperatorID: "operator", QualificationID: "qualification", QualificationUntil: checkedAt.Add(time.Hour)}
	result, err := RevalidateReadiness(input, []string{"T-1"}, "operator", checkedAt.Add(40*time.Minute))
	if err != nil || result.Open || len(result.Failures) == 0 {
		t.Fatalf("首条观察时校准过期必须关闭门禁: %#v %v", result, err)
	}
}
