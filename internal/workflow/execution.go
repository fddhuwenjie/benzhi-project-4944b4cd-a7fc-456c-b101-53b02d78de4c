package workflow

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"polar-thaw/internal/quality"
)

type ObservationCommand struct {
	RequestID        string      `json:"request_id"`
	ExpectedRevision int64       `json:"expected_revision"`
	Observation      Observation `json:"observation"`
	RecordedBy       string      `json:"recorded_by"`
}

func (s *Service) RecordObservation(ctx context.Context, batchID string, in ObservationCommand) (CommandResponse, error) {
	if strings.TrimSpace(in.RecordedBy) == "" || strings.TrimSpace(in.Observation.ObservationID) == "" || in.Observation.RecordedAt.IsZero() {
		return CommandResponse{}, validation("观察标识、记录时间和记录人不能为空")
	}
	current, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return CommandResponse{}, err
	}
	if current.Experiment != nil && len(current.Experiment.Observations) == 0 {
		if current.Experiment.ReadinessGate == nil || !current.Experiment.ReadinessGate.Open || current.Experiment.CurrentReadinessEvidence == nil {
			return CommandResponse{}, ErrInvalidState
		}
		gate, checkErr := quality.RevalidateReadiness(*current.Experiment.CurrentReadinessEvidence, current.Experiment.Plan.InstrumentSet, current.Experiment.Plan.OperatorID, in.Observation.RecordedAt)
		if checkErr != nil || !gate.Open {
			failures := append([]string(nil), gate.Failures...)
			if checkErr != nil {
				failures = append(failures, checkErr.Error())
			}
			_, commitErr := s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
				if batch.Experiment == nil || batch.Experiment.CurrentReadinessEvidence == nil || !allowed(batch.Status, StatusReady, StatusPlanApproved) {
					return "", "", nil, ErrInvalidState
				}
				gate.Open = false
				batch.Experiment.ReadinessGate = &gate
				attempt := ReadinessAttempt{Attempt: len(batch.Experiment.ReadinessAttempts) + 1, PreviousAttempt: len(batch.Experiment.ReadinessAttempts), Evidence: *batch.Experiment.CurrentReadinessEvidence, Result: gate, CheckedAt: in.Observation.RecordedAt}
				batch.Experiment.ReadinessAttempts = append(batch.Experiment.ReadinessAttempts, attempt)
				batch.Status = StatusPlanApproved
				batch.Experiment.Status = StatusPlanApproved
				return "readiness.denied", in.RecordedBy, attempt, nil
			})
			if commitErr != nil {
				return CommandResponse{}, commitErr
			}
			return CommandResponse{}, fmt.Errorf("%w: 门禁证据在开工时已失效：%s", ErrInvalidState, strings.Join(failures, "；"))
		}
	}
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if !allowed(batch.Status, StatusReady, StatusInProgress) || batch.Experiment == nil || batch.Experiment.ReadinessGate == nil || !batch.Experiment.ReadinessGate.Open {
			return "", "", nil, ErrInvalidState
		}
		observation := in.Observation
		if strings.TrimSpace(observation.ObservationID) == "" || strings.TrimSpace(observation.Step) == "" || strings.TrimSpace(in.RecordedBy) == "" || observation.RecordedAt.IsZero() || observation.ElapsedMinutes < 0 || math.IsNaN(observation.AvailableVolumeML) || math.IsInf(observation.AvailableVolumeML, 0) || observation.AvailableVolumeML < 0 || math.IsNaN(observation.ProcessLossML) || math.IsInf(observation.ProcessLossML, 0) || observation.ProcessLossML < 0 {
			return "", "", nil, validation("观察标识、步骤、记录时间或记录人无效")
		}
		if len(batch.Experiment.Observations) == 0 && batch.Experiment.CurrentReadinessEvidence != nil {
			currentGate, err := quality.RevalidateReadiness(*batch.Experiment.CurrentReadinessEvidence, batch.Experiment.Plan.InstrumentSet, batch.Experiment.Plan.OperatorID, observation.RecordedAt)
			if err != nil || !currentGate.Open {
				failures := currentGate.Failures
				if err != nil {
					failures = append(failures, err.Error())
				}
				return "", "", nil, fmt.Errorf("%w: 门禁证据在开工时已失效：%s", ErrInvalidState, strings.Join(failures, "；"))
			}
		}
		if observation.StepSequence == 0 {
			observation.StepSequence = len(batch.Experiment.Observations) + 1
		}
		if observation.StepSequence != len(batch.Experiment.Observations)+1 {
			return "", "", nil, validation("step_sequence 必须连续递增")
		}
		aliquotIndex := make(map[string]struct{})
		for _, existing := range batch.Experiment.Observations {
			for _, aliquot := range existing.Aliquots {
				aliquotIndex[aliquot.AliquotID] = struct{}{}
			}
		}
		maximumGap := 0
		for _, existing := range batch.Experiment.Observations {
			if existing.ObservationID == observation.ObservationID {
				return "", "", nil, validation("observation_id 已存在")
			}
			if !observation.RecordedAt.After(existing.RecordedAt) || observation.ElapsedMinutes <= existing.ElapsedMinutes {
				return "", "", nil, validation("观察必须按时间顺序提交")
			}
		}
		if count := len(batch.Experiment.Observations); count > 0 {
			maximumGap = observation.ElapsedMinutes - batch.Experiment.Observations[count-1].ElapsedMinutes
		}
		seenAliquots := make(map[string]struct{})
		totalVolume := 0.0
		for _, aliquot := range observation.Aliquots {
			if strings.TrimSpace(aliquot.AliquotID) == "" || math.IsNaN(aliquot.VolumeML) || math.IsInf(aliquot.VolumeML, 0) || aliquot.VolumeML <= 0 || strings.TrimSpace(aliquot.Container) == "" {
				return "", "", nil, validation("分装标识、体积或容器无效")
			}
			if _, exists := seenAliquots[aliquot.AliquotID]; exists {
				return "", "", nil, validation("分装标识重复")
			}
			if _, exists := aliquotIndex[aliquot.AliquotID]; exists {
				return "", "", nil, validation("aliquot_id 已在本实验中形成")
			}
			seenAliquots[aliquot.AliquotID] = struct{}{}
			totalVolume += aliquot.VolumeML
		}
		assessment, err := quality.EvaluateMeasurement(quality.MeasurementInput{ElapsedMinutes: observation.ElapsedMinutes, TemperatureC: observation.TemperatureC, ContaminationPPB: observation.ContaminationPPB, BaselinePPB: batch.ContaminationBaseline, TargetTempC: batch.Experiment.Plan.TargetTempC, MaxDurationMin: batch.Experiment.Plan.MaxDurationMin, AliquotCount: len(observation.Aliquots), TotalVolumeML: totalVolume, Final: observation.Final})
		if err != nil {
			return "", "", nil, validation(err.Error())
		}
		cumulative := batch.Experiment.ExecutionSummary.CumulativeAliquotVolumeML + totalVolume
		if observation.Final && observation.AvailableVolumeML > 0 {
			unexplained := observation.AvailableVolumeML - cumulative - observation.ProcessLossML
			if math.Abs(unexplained) > 0.01 {
				return "", "", nil, validation(fmt.Sprintf("分装体积不守恒，未解释差额为 %.3f ml", unexplained))
			}
		}
		samplingLimit := batch.Experiment.Plan.SamplingIntervalMin
		if samplingLimit <= 0 {
			samplingLimit = 5
		}
		if maximumGap > samplingLimit {
			assessment.WithinControl = false
			assessment.RequiresAnomaly = true
			assessment.CanComplete = false
			assessment.Findings = append(assessment.Findings, fmt.Sprintf("采样间隔 %d 分钟超过方案限制 %d 分钟", maximumGap, samplingLimit))
		}
		observation.Assessment = &assessment
		batch.Experiment.Observations = append(batch.Experiment.Observations, observation)
		updateExecutionSummary(batch.Experiment)
		batch.Status = StatusInProgress
		batch.Experiment.Status = StatusInProgress
		if assessment.RequiresAnomaly {
			batch.Status = StatusPaused
			batch.Experiment.Status = StatusPaused
			return "observation.deviation", in.RecordedBy, observation, nil
		}
		if observation.Final {
			if !assessment.CanComplete {
				return "", "", nil, fmt.Errorf("%w: 最终测量未达到完成条件，必须先登记异常", ErrInvalidState)
			}
			for _, anomaly := range batch.Experiment.Anomalies {
				if !anomaly.Resolved && !anomaly.Assessment.RequiresReject {
					return "", "", nil, fmt.Errorf("%w: 存在未闭环异常", ErrInvalidState)
				}
			}
			batch.Status = StatusCompleted
			batch.Experiment.Status = StatusCompleted
			return "experiment.completed", in.RecordedBy, observation, nil
		}
		return "observation.recorded", in.RecordedBy, observation, nil
	})
}

func updateExecutionSummary(experiment *ThawExperiment) {
	summary := ExecutionSummary{ObservationCount: len(experiment.Observations)}
	for index, observation := range experiment.Observations {
		if index == 0 || observation.TemperatureC > summary.TemperaturePeakC {
			summary.TemperaturePeakC = observation.TemperatureC
		}
		if observation.ContaminationPPB > summary.ContaminationPeakPPB {
			summary.ContaminationPeakPPB = observation.ContaminationPPB
		}
		if index > 0 {
			gap := observation.ElapsedMinutes - experiment.Observations[index-1].ElapsedMinutes
			if gap > summary.MaximumSamplingIntervalMin {
				summary.MaximumSamplingIntervalMin = gap
			}
		}
		for _, aliquot := range observation.Aliquots {
			summary.CumulativeAliquotVolumeML += aliquot.VolumeML
		}
		if observation.AvailableVolumeML > 0 {
			summary.AvailableVolumeML = observation.AvailableVolumeML
		}
		summary.ProcessLossML = observation.ProcessLossML
	}
	summary.UnexplainedLossML = math.Round((summary.AvailableVolumeML-summary.CumulativeAliquotVolumeML-summary.ProcessLossML)*1000) / 1000
	experiment.ExecutionSummary = summary
}

type AnomalyCommand struct {
	RequestID          string               `json:"request_id"`
	ExpectedRevision   int64                `json:"expected_revision"`
	AnomalyID          string               `json:"anomaly_id"`
	Anomaly            quality.AnomalyInput `json:"anomaly"`
	ReportedBy         string               `json:"reported_by"`
	AffectedAliquotIDs []string             `json:"affected_aliquot_ids,omitempty"`
}

func (s *Service) ReportAnomaly(ctx context.Context, batchID string, in AnomalyCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if !allowed(batch.Status, StatusReady, StatusInProgress, StatusPaused) || batch.Experiment == nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.AnomalyID) == "" || strings.TrimSpace(in.ReportedBy) == "" {
			return "", "", nil, validation("anomaly_id 和 reported_by 不能为空")
		}
		for _, existing := range batch.Experiment.Anomalies {
			if existing.AnomalyID == in.AnomalyID {
				return "", "", nil, validation("anomaly_id 已存在")
			}
		}
		formed := make(map[string]struct{})
		allIDs := make([]string, 0)
		for _, observation := range batch.Experiment.Observations {
			for _, aliquot := range observation.Aliquots {
				formed[aliquot.AliquotID] = struct{}{}
				allIDs = append(allIDs, aliquot.AliquotID)
			}
		}
		affected := append([]string(nil), in.AffectedAliquotIDs...)
		if len(affected) == 0 && in.Anomaly.AffectedAliquots > 0 && in.Anomaly.AffectedAliquots <= len(allIDs) {
			affected = append(affected, allIDs[:in.Anomaly.AffectedAliquots]...)
		}
		seenAffected := make(map[string]struct{})
		for _, id := range affected {
			if _, ok := formed[id]; !ok {
				return "", "", nil, validation("受影响 aliquot_id 尚未形成：" + id)
			}
			if _, duplicate := seenAffected[id]; duplicate {
				return "", "", nil, validation("affected_aliquot_ids 重复")
			}
			seenAffected[id] = struct{}{}
		}
		anomalyInput := in.Anomaly
		if len(affected) > 0 {
			anomalyInput.AffectedAliquots = len(affected)
		}
		assessment, err := quality.ClassifyAnomaly(anomalyInput, batch.ContaminationBaseline)
		if err != nil {
			return "", "", nil, validation(err.Error())
		}
		isolated := affected
		if assessment.RequiresReject {
			isolated = append([]string(nil), allIDs...)
		}
		sort.Strings(isolated)
		anomaly := Anomaly{AnomalyID: in.AnomalyID, Input: anomalyInput, Assessment: assessment, ReportedBy: in.ReportedBy, ReportedAt: s.now(), AffectedAliquotIDs: affected, IsolatedAliquotIDs: isolated}
		batch.Experiment.Anomalies = append(batch.Experiment.Anomalies, anomaly)
		updateAnomalySummary(batch.Experiment)
		if assessment.RequiresPause {
			batch.Status = StatusPaused
			batch.Experiment.Status = StatusPaused
		}
		return "anomaly.reported", in.ReportedBy, anomaly, nil
	})
}

type CorrectionCommand struct {
	RequestID        string                        `json:"request_id"`
	ExpectedRevision int64                         `json:"expected_revision"`
	ActionID         string                        `json:"action_id"`
	AnomalyID        string                        `json:"anomaly_id"`
	Action           quality.CorrectiveActionInput `json:"action"`
}

func (s *Service) CorrectAnomaly(ctx context.Context, batchID string, in CorrectionCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if batch.Status != StatusPaused || batch.Experiment == nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.ActionID) == "" || strings.TrimSpace(in.AnomalyID) == "" {
			return "", "", nil, validation("action_id 和 anomaly_id 不能为空")
		}
		for _, existing := range batch.Experiment.CorrectiveActions {
			if existing.ActionID == in.ActionID {
				return "", "", nil, validation("action_id 已在本实验中使用")
			}
		}
		index := -1
		for i := range batch.Experiment.Anomalies {
			if batch.Experiment.Anomalies[i].AnomalyID == in.AnomalyID {
				index = i
				break
			}
		}
		if index < 0 {
			return "", "", nil, validation("指定异常不存在")
		}
		anomaly := &batch.Experiment.Anomalies[index]
		if anomaly.Resolved {
			return "", "", nil, validation("异常已经闭环")
		}
		result, err := quality.VerifyCorrection(in.Action, anomaly.Assessment, batch.ContaminationBaseline, batch.Experiment.Plan.OperatorID)
		if err != nil {
			return "", "", nil, validation(err.Error())
		}
		action := CorrectiveAction{ActionID: in.ActionID, AnomalyID: in.AnomalyID, Input: in.Action, Result: result, CreatedAt: s.now()}
		batch.Experiment.CorrectiveActions = append(batch.Experiment.CorrectiveActions, action)
		if result.Effective {
			anomaly.Resolved = true
			updateAnomalySummary(batch.Experiment)
			if batch.Experiment.AnomalySummary.OpenCount == 0 && len(batch.Experiment.AnomalySummary.RejectInterlockReasons) == 0 {
				batch.Status = StatusInProgress
				batch.Experiment.Status = StatusInProgress
				return "experiment.recovered", in.Action.VerifiedBy, action, nil
			}
			return "anomaly.closed", in.Action.VerifiedBy, action, nil
		}
		updateAnomalySummary(batch.Experiment)
		return "correction.ineffective", in.Action.VerifiedBy, action, nil
	})
}

func updateAnomalySummary(experiment *ThawExperiment) {
	isolated := make(map[string]struct{})
	rejects := make([]string, 0)
	open := 0
	for _, anomaly := range experiment.Anomalies {
		if !anomaly.Resolved {
			open++
			for _, id := range anomaly.IsolatedAliquotIDs {
				isolated[id] = struct{}{}
			}
		}
		if anomaly.Assessment.RequiresReject {
			rejects = append(rejects, "关键异常 "+anomaly.AnomalyID+" 只能进入拒绝复核")
		}
	}
	ids := make([]string, 0, len(isolated))
	for id := range isolated {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	experiment.AnomalySummary = AnomalySummary{OpenCount: open, IsolatedAliquotIDs: ids, RejectInterlockReasons: rejects}
}
