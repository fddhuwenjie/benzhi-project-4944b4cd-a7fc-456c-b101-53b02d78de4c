package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Service struct {
	store           Store
	archives        ArchiveBuilder
	now             func() time.Time
	locksMu         sync.Mutex
	locks           map[string]*sync.Mutex
	evidenceCacheMu sync.RWMutex
	evidenceCache   map[string]EvidenceSummary
}

func NewService(store Store, archives ArchiveBuilder) *Service {
	return &Service{store: store, archives: archives, now: func() time.Time { return time.Now().UTC() }, locks: make(map[string]*sync.Mutex), evidenceCache: make(map[string]EvidenceSummary)}
}

func (s *Service) GetBatch(ctx context.Context, batchID string) (IceCoreBatch, error) {
	snapshot, err := s.store.Get(ctx, strings.TrimSpace(batchID))
	if err != nil {
		return IceCoreBatch{}, err
	}
	var batch IceCoreBatch
	if err := json.Unmarshal(snapshot.Payload, &batch); err != nil {
		return IceCoreBatch{}, fmt.Errorf("读取批次快照: %w", err)
	}
	preflight, err := s.buildPreflight(ctx, batch)
	if err != nil {
		return IceCoreBatch{}, err
	}
	batch.ReviewPreflight = &preflight
	return batch, nil
}

func (s *Service) Archive(ctx context.Context, batchID string) ([]byte, string, bool, error) {
	batch, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return nil, "", false, err
	}
	if !allowed(batch.Status, StatusReleased, StatusRejected, StatusArchived) {
		return nil, "", false, fmt.Errorf("%w: 仅最终决定后可生成档案", ErrInvalidState)
	}
	archive, err := s.store.Archived(ctx, batchID)
	if err != nil {
		return nil, "", false, err
	}
	return append([]byte(nil), archive.Body...), archive.Digest, s.archives.VerifyArchive(archive.Body, archive.Digest), nil
}

type ArchiveVerification struct {
	BodyDigestMatches     bool `json:"body_digest_matches"`
	ExpectedDigestMatches bool `json:"expected_digest_matches"`
	EvidenceChainMatches  bool `json:"evidence_chain_matches"`
	EvidenceCountMatches  bool `json:"evidence_count_matches"`
	DecisionMatches       bool `json:"decision_matches"`
}

func (s *Service) VerifyArchived(ctx context.Context, batchID, expectedDigest string) ([]byte, SealedArchive, ArchiveVerification, bool, error) {
	batch, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return nil, SealedArchive{}, ArchiveVerification{}, false, err
	}
	archive, err := s.store.Archived(ctx, batchID)
	if err != nil {
		return nil, SealedArchive{}, ArchiveVerification{}, false, err
	}
	records, err := s.store.Evidence(ctx, batchID)
	if err != nil {
		return nil, SealedArchive{}, ArchiveVerification{}, false, err
	}
	head := ""
	if len(records) > 0 {
		head = records[len(records)-1].RecordDigest
	}
	decision := ""
	if batch.Decision != nil {
		decision = batch.Decision.Decision
	}
	checks := ArchiveVerification{BodyDigestMatches: s.archives.VerifyArchive(archive.Body, archive.Digest), ExpectedDigestMatches: expectedDigest == "" || expectedDigest == archive.Digest, EvidenceChainMatches: s.store.VerifyBatchEvidence(ctx, batchID) == nil && archive.ChainHead == head, EvidenceCountMatches: archive.EvidenceCount == len(records), DecisionMatches: archive.Decision == decision && archive.FinalRevision == batch.Revision}
	verified := checks.BodyDigestMatches && checks.ExpectedDigestMatches && checks.EvidenceChainMatches && checks.EvidenceCountMatches && checks.DecisionMatches
	return append([]byte(nil), archive.Body...), archive, checks, verified, nil
}

type EvidenceSummary struct {
	BatchID         string          `json:"batch_id"`
	RecordCount     int             `json:"record_count"`
	ChainHead       string          `json:"chain_head"`
	Verified        bool            `json:"verified"`
	ArchiveState    string          `json:"archive_state"`
	FinalRevision   int64           `json:"final_revision"`
	ArchiveDigest   string          `json:"archive_digest,omitempty"`
	EventKindCounts map[string]int  `json:"event_kind_counts"`
	Verification    map[string]bool `json:"verification"`
}

func (s *Service) VerifyEvidence(ctx context.Context, batchID string) (EvidenceSummary, error) {
	return s.VerifyEvidenceDigest(ctx, batchID, "")
}

func (s *Service) VerifyEvidenceDigest(ctx context.Context, batchID, expectedDigest string) (EvidenceSummary, error) {
	s.evidenceCacheMu.RLock()
	cached, found := s.evidenceCache[batchID]
	s.evidenceCacheMu.RUnlock()
	if found {
		return cached, nil
	}
	batch, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return EvidenceSummary{}, err
	}
	records, err := s.store.Evidence(ctx, batchID)
	if err != nil {
		return EvidenceSummary{}, err
	}
	if len(records) == 0 {
		return EvidenceSummary{}, fmt.Errorf("批次没有证据记录")
	}
	kindCounts := make(map[string]int)
	for _, record := range records {
		kindCounts[record.Kind]++
	}
	if err := s.store.VerifyBatchEvidence(ctx, batchID); err != nil {
		return EvidenceSummary{BatchID: batchID, RecordCount: len(records), ChainHead: records[len(records)-1].RecordDigest, Verified: false}, nil
	}
	for index, record := range records {
		if index == 0 && record.PreviousDigest != "" {
			return EvidenceSummary{BatchID: batchID, RecordCount: len(records), Verified: false}, nil
		}
		if index > 0 && record.PreviousDigest != records[index-1].RecordDigest {
			return EvidenceSummary{BatchID: batchID, RecordCount: len(records), ChainHead: records[len(records)-1].RecordDigest, Verified: false}, nil
		}
	}
	state := "active"
	if batch.Status == StatusArchived {
		state = "sealed"
	}
	summary := EvidenceSummary{BatchID: batchID, RecordCount: len(records), ChainHead: records[len(records)-1].RecordDigest, Verified: true, ArchiveState: state, FinalRevision: batch.Revision, EventKindCounts: kindCounts, Verification: map[string]bool{"evidence_chain": true}}
	if state == "sealed" {
		archive, err := s.store.Archived(ctx, batchID)
		if err != nil {
			summary.Verified = false
			summary.Verification["archive_present"] = false
			return summary, nil
		}
		summary.ArchiveDigest = archive.Digest
		summary.Verification["archive_present"] = true
		summary.Verification["archive_digest"] = expectedDigest == "" || expectedDigest == archive.Digest
		summary.Verification["record_count"] = archive.EvidenceCount == len(records)
		summary.Verification["chain_head"] = archive.ChainHead == summary.ChainHead
		summary.Verified = summary.Verified && summary.Verification["archive_digest"] && summary.Verification["record_count"] && summary.Verification["chain_head"]
	}
	s.evidenceCacheMu.Lock()
	s.evidenceCache[batchID] = summary
	s.evidenceCacheMu.Unlock()
	return summary, nil
}

type mutation func(*IceCoreBatch) (event string, actor string, result any, err error)

func (s *Service) replayCommand(ctx context.Context, requestID string, command any) (CommandResponse, bool, error) {
	if strings.TrimSpace(requestID) == "" {
		return CommandResponse{}, false, nil
	}
	commandBytes, err := json.Marshal(command)
	if err != nil {
		return CommandResponse{}, false, err
	}
	hash := sha256.Sum256(commandBytes)
	fingerprint := hex.EncodeToString(hash[:])
	storedFingerprint, responseBytes, found, err := s.store.FindRequest(ctx, requestID)
	if err != nil || !found {
		return CommandResponse{}, false, err
	}
	if storedFingerprint != fingerprint {
		return CommandResponse{}, false, ErrRequestReuse
	}
	var response CommandResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil {
		return CommandResponse{}, false, err
	}
	response.IdempotentReplay = true
	return response, true, nil
}

func (s *Service) mutate(ctx context.Context, batchID, requestID string, expected int64, command any, fn mutation) (CommandResponse, error) {
	if strings.TrimSpace(requestID) == "" {
		return CommandResponse{}, fmt.Errorf("%w: request_id 不能为空", ErrValidation)
	}
	commandBytes, err := json.Marshal(command)
	if err != nil {
		return CommandResponse{}, err
	}
	hash := sha256.Sum256(commandBytes)
	fingerprint := hex.EncodeToString(hash[:])
	lock := s.batchLock(batchID)
	lock.Lock()
	defer lock.Unlock()
	storedFingerprint, responseBytes, found, err := s.store.FindRequest(ctx, requestID)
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
	batch, err := s.GetBatch(ctx, batchID)
	if err != nil {
		return CommandResponse{}, err
	}
	if batch.Status == StatusArchived {
		return CommandResponse{}, fmt.Errorf("%w: 批次档案已封存，禁止业务写入", ErrInvalidState)
	}
	if batch.Revision != expected {
		return CommandResponse{}, fmt.Errorf("%w: expected=%d actual=%d", ErrConflict, expected, batch.Revision)
	}
	previous := batch.Status
	event, actor, result, err := fn(&batch)
	if err != nil {
		return CommandResponse{}, err
	}
	batch.Revision++
	batch.ReviewPreflight = nil
	if batch.Experiment != nil {
		batch.Experiment.Revision = batch.Revision
	}
	resultBytes, err := json.Marshal(result)
	if err != nil {
		return CommandResponse{}, err
	}
	response := CommandResponse{BatchID: batch.BatchID, PreviousStatus: previous, Status: batch.Status, Revision: batch.Revision, Event: event, Result: resultBytes}
	snapshotBytes, err := json.Marshal(batch)
	if err != nil {
		return CommandResponse{}, err
	}
	responseBytes, err = json.Marshal(response)
	if err != nil {
		return CommandResponse{}, err
	}
	experimentID := ""
	if batch.Experiment != nil {
		experimentID = batch.Experiment.ExperimentID
	}
	commitResult, err := s.store.Commit(ctx, Commit{BatchID: batch.BatchID, ExpectedRevision: expected, NewRevision: batch.Revision, Snapshot: snapshotBytes, RequestID: requestID, RequestFingerprint: fingerprint, Response: responseBytes, EventKind: event, EventPayload: resultBytes, Actor: actor, ExperimentID: experimentID, OccurredAt: s.now()})
	if err != nil {
		return CommandResponse{}, err
	}
	s.invalidateEvidenceCache(batch.BatchID)
	response.EvidenceDigest = commitResult.EvidenceDigest
	return response, nil
}

func (s *Service) batchLock(id string) *sync.Mutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	if lock, exists := s.locks[id]; exists {
		return lock
	}
	lock := &sync.Mutex{}
	s.locks[id] = lock
	return lock
}

// invalidateEvidenceCache 清除指定批次的证据摘要缓存，确保后续查询读取最新状态。
func (s *Service) invalidateEvidenceCache(batchID string) {
	s.evidenceCacheMu.Lock()
	delete(s.evidenceCache, batchID)
	s.evidenceCacheMu.Unlock()
}

func validation(message string) error { return fmt.Errorf("%w: %s", ErrValidation, message) }

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
