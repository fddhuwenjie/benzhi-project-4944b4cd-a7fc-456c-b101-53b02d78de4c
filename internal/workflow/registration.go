package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"polar-thaw/internal/quality"
)

type RegisterInput struct {
	RequestID                 string                       `json:"request_id"`
	BatchID                   string                       `json:"batch_id"`
	CollectionSite            string                       `json:"collection_site"`
	CoreDepthM                float64                      `json:"core_depth_m"`
	CollectedAt               time.Time                    `json:"collected_at"`
	Custodian                 string                       `json:"custodian"`
	StorageTemperatureC       float64                      `json:"storage_temperature_c"`
	ContaminationBaseline     float64                      `json:"contamination_baseline_ppb"`
	CollectionID              string                       `json:"collection_id"`
	HandedOverAt              time.Time                    `json:"handed_over_at"`
	TemperatureReadings       []quality.TemperatureReading `json:"temperature_readings"`
	ContaminationBlankControl quality.BlankControl         `json:"contamination_blank_control"`
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (CommandResponse, error) {
	in.BatchID = strings.TrimSpace(in.BatchID)
	if in.RequestID == "" || in.BatchID == "" || strings.TrimSpace(in.CollectionSite) == "" || strings.TrimSpace(in.Custodian) == "" {
		return CommandResponse{}, validation("request_id、batch_id、collection_site 和 custodian 不能为空")
	}
	if math.IsNaN(in.CoreDepthM) || math.IsInf(in.CoreDepthM, 0) || math.IsNaN(in.StorageTemperatureC) || math.IsInf(in.StorageTemperatureC, 0) || math.IsNaN(in.ContaminationBaseline) || math.IsInf(in.ContaminationBaseline, 0) || in.CoreDepthM <= 0 || in.CollectedAt.IsZero() || in.CollectedAt.After(s.now()) || in.StorageTemperatureC < -80 || in.StorageTemperatureC > 0 || in.ContaminationBaseline < 0 {
		return CommandResponse{}, validation("深度、采集时间、温度或污染基线无效")
	}
	// 保留原登记字段的兼容语义，同时把它们规范化成完整基线证据。
	if strings.TrimSpace(in.CollectionID) == "" {
		in.CollectionID = in.BatchID
	}
	if in.HandedOverAt.IsZero() {
		in.HandedOverAt = in.CollectedAt.Add(time.Minute)
	}
	if len(in.TemperatureReadings) == 0 {
		in.TemperatureReadings = []quality.TemperatureReading{{RecordedAt: in.CollectedAt, TemperatureC: in.StorageTemperatureC}, {RecordedAt: in.HandedOverAt, TemperatureC: in.StorageTemperatureC}}
	}
	if strings.TrimSpace(in.ContaminationBlankControl.ControlID) == "" {
		in.ContaminationBlankControl = quality.BlankControl{ControlID: "legacy-baseline", MeasuredPPB: 0, Valid: true}
	}
	verification, err := quality.VerifyAndDigestBaseline(quality.BaselineInput{CollectionID: in.CollectionID, CollectionSite: in.CollectionSite, CollectedAt: in.CollectedAt, HandedOverAt: in.HandedOverAt, TemperatureReadings: in.TemperatureReadings, BlankControl: in.ContaminationBlankControl, ContaminationPPB: in.ContaminationBaseline})
	if err != nil {
		return CommandResponse{}, err
	}
	if !verification.Valid {
		return CommandResponse{}, validation(strings.Join(verification.Failures, "; "))
	}
	commandBytes, _ := json.Marshal(in)
	hash := sha256.Sum256(commandBytes)
	fingerprint := hex.EncodeToString(hash[:])
	lock := s.batchLock(in.BatchID)
	lock.Lock()
	defer lock.Unlock()
	storedFingerprint, responseBytes, found, err := s.store.FindRequest(ctx, in.RequestID)
	if err != nil {
		return CommandResponse{}, err
	}
	if found {
		if storedFingerprint != fingerprint {
			return CommandResponse{}, ErrRequestReuse
		}
		var response CommandResponse
		if err := json.Unmarshal(responseBytes, &response); err != nil {
			return CommandResponse{}, err
		}
		response.IdempotentReplay = true
		return response, nil
	}
	if snapshot, err := s.store.Get(ctx, in.BatchID); err == nil {
		var existing IceCoreBatch
		if json.Unmarshal(snapshot.Payload, &existing) == nil && existing.Status == StatusArchived {
			return CommandResponse{}, fmt.Errorf("%w: 批次档案已封存，禁止业务写入", ErrInvalidState)
		}
		return CommandResponse{}, fmt.Errorf("%w: batch_id 已存在", ErrConflict)
	} else if !isNotFound(err) {
		return CommandResponse{}, err
	}
	now := s.now()
	batch := IceCoreBatch{BatchID: in.BatchID, CollectionSite: strings.TrimSpace(in.CollectionSite), CoreDepthM: in.CoreDepthM, CollectedAt: in.CollectedAt.UTC(), Custodian: strings.TrimSpace(in.Custodian), StorageTemperatureC: in.StorageTemperatureC, ContaminationBaseline: in.ContaminationBaseline, BaselineFrozenAt: now, CollectionID: strings.TrimSpace(in.CollectionID), HandedOverAt: in.HandedOverAt.UTC(), TemperatureReadings: in.TemperatureReadings, ContaminationBlankControl: in.ContaminationBlankControl, BaselineVerification: verification, FrozenBaselineDigest: verification.Digest, Status: StatusRegistered, Revision: 1, CreatedAt: now, RiskHistory: []RiskAssessmentRecord{}}
	snapshot, _ := json.Marshal(batch)
	result, _ := json.Marshal(map[string]any{"baseline_frozen": true, "baseline_frozen_at": now, "frozen_digest": verification.Digest, "verification": verification})
	response := CommandResponse{BatchID: batch.BatchID, Status: batch.Status, Revision: 1, Event: "batch.registered", Result: result}
	responseBytes, _ = json.Marshal(response)
	commit, err := s.store.Commit(ctx, Commit{BatchID: batch.BatchID, ExpectedRevision: 0, NewRevision: 1, Snapshot: snapshot, RequestID: in.RequestID, RequestFingerprint: fingerprint, Response: responseBytes, EventKind: response.Event, EventPayload: result, Actor: batch.Custodian, OccurredAt: now})
	if err != nil {
		return CommandResponse{}, err
	}
	s.invalidateEvidenceCache(batch.BatchID)
	response.EvidenceDigest = commit.EvidenceDigest
	return response, nil
}

type RiskCommand struct {
	RequestID         string `json:"request_id"`
	ExpectedRevision  int64  `json:"expected_revision"`
	HandlingTransfers int    `json:"handling_transfers"`
	VisibleFractures  int    `json:"visible_fractures"`
	PackagingIntact   bool   `json:"packaging_intact"`
	AssessorID        string `json:"assessor_id"`
	Reason            string `json:"reason,omitempty"`
}

func (s *Service) AssessRisk(ctx context.Context, batchID string, in RiskCommand) (CommandResponse, error) {
	return s.mutate(ctx, batchID, in.RequestID, in.ExpectedRevision, in, func(batch *IceCoreBatch) (string, string, any, error) {
		if !allowed(batch.Status, StatusRegistered, StatusRiskAssessed) || batch.Experiment != nil {
			return "", "", nil, ErrInvalidState
		}
		if strings.TrimSpace(in.AssessorID) == "" {
			return "", "", nil, validation("assessor_id 不能为空")
		}
		if batch.Status == StatusRiskAssessed && strings.TrimSpace(in.Reason) == "" {
			return "", "", nil, validation("复评 reason 不能为空")
		}
		riskInput := quality.RiskInput{BaselinePPB: batch.ContaminationBaseline, StorageTempC: batch.StorageTemperatureC, HandlingTransfers: in.HandlingTransfers, VisibleFractures: in.VisibleFractures, PackagingIntact: in.PackagingIntact}
		result, err := quality.AssessRisk(riskInput)
		if err != nil {
			return "", "", nil, validation(err.Error())
		}
		previous := make([]quality.RiskResult, 0, len(batch.RiskHistory))
		for _, item := range batch.RiskHistory {
			previous = append(previous, item.Result)
		}
		result = quality.MergeRestrictions(previous, result)
		event := "risk.assessed"
		if batch.Status == StatusRiskAssessed {
			event = "risk.reassessed"
		}
		batch.RiskHistory = append(batch.RiskHistory, RiskAssessmentRecord{Sequence: len(batch.RiskHistory) + 1, AssessedAt: s.now(), Input: riskInput, Result: result, Reason: strings.TrimSpace(in.Reason), AssessorID: strings.TrimSpace(in.AssessorID)})
		batch.Risk = &result
		batch.Status = StatusRiskAssessed
		return event, in.AssessorID, result, nil
	})
}
