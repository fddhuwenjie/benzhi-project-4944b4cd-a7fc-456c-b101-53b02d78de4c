package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/workflow"
)

func (d *Database) Evidence(ctx context.Context, batchID string) ([]workflow.EvidenceRecord, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT evidence_id, experiment_id, kind, payload, payload_digest, submitted_by, submitted_at, previous_digest, record_digest, archive_state FROM evidence_index WHERE batch_id = ? ORDER BY sequence`, batchID)
	if err != nil {
		return nil, fmt.Errorf("读取证据索引: %w", err)
	}
	defer rows.Close()
	records := make([]workflow.EvidenceRecord, 0)
	for rows.Next() {
		var record workflow.EvidenceRecord
		var submittedAt string
		record.BatchID = batchID
		if err := rows.Scan(&record.EvidenceID, &record.ExperimentID, &record.Kind, &record.Payload, &record.PayloadDigest, &record.SubmittedBy, &submittedAt, &record.PreviousDigest, &record.RecordDigest, &record.ArchiveState); err != nil {
			return nil, err
		}
		record.SubmittedAt, err = time.Parse(time.RFC3339Nano, submittedAt)
		if err != nil {
			return nil, fmt.Errorf("解析证据时间: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (d *Database) VerifyIntegrity(ctx context.Context) error {
	var result string
	if err := d.db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); err != nil {
		return fmt.Errorf("执行 SQLite 完整性检查: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("SQLite 完整性检查失败: %s", result)
	}
	if err := d.verifySnapshots(ctx); err != nil {
		return err
	}
	if err := d.verifyCommandResults(ctx); err != nil {
		return err
	}
	rows, err := d.db.QueryContext(ctx, `SELECT DISTINCT batch_id FROM evidence_index ORDER BY batch_id`)
	if err != nil {
		return err
	}
	var batchIDs []string
	for rows.Next() {
		var batchID string
		if err := rows.Scan(&batchID); err != nil {
			rows.Close()
			return err
		}
		batchIDs = append(batchIDs, batchID)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, batchID := range batchIDs {
		if err := d.VerifyBatchEvidence(ctx, batchID); err != nil {
			return fmt.Errorf("批次 %s 证据链校验失败: %w", batchID, err)
		}
	}
	return d.verifySealedArchives(ctx)
}

func (d *Database) verifySealedArchives(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, `SELECT batch_id, final_revision, body, archive_digest, evidence_count, chain_head, decision FROM sealed_archives ORDER BY batch_id`)
	if err != nil {
		return err
	}
	type sealedRow struct {
		batchID, digest, chainHead, decision string
		finalRevision                        int64
		body                                 []byte
		evidenceCount                        int
	}
	archives := make([]sealedRow, 0)
	for rows.Next() {
		var item sealedRow
		if err := rows.Scan(&item.batchID, &item.finalRevision, &item.body, &item.digest, &item.evidenceCount, &item.chainHead, &item.decision); err != nil {
			rows.Close()
			return err
		}
		archives = append(archives, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range archives {
		if !(evidence.Builder{}).VerifyArchive(item.body, item.digest) {
			return fmt.Errorf("批次 %s 的封存档案摘要或正文无效", item.batchID)
		}
		var revision int64
		var snapshot []byte
		if err := d.db.QueryRowContext(ctx, `SELECT revision, payload FROM aggregate_snapshots WHERE batch_id = ?`, item.batchID).Scan(&revision, &snapshot); err != nil {
			return err
		}
		var batch workflow.IceCoreBatch
		if err := json.Unmarshal(snapshot, &batch); err != nil {
			return err
		}
		records, err := d.Evidence(ctx, item.batchID)
		if err != nil {
			return err
		}
		head := evidence.LastDigest(records)
		actualDecision := ""
		if batch.Decision != nil {
			actualDecision = batch.Decision.Decision
		}
		if revision != item.finalRevision || item.evidenceCount != len(records) || item.chainHead != head || item.decision != actualDecision {
			return fmt.Errorf("批次 %s 的封存档案元数据与聚合或证据链不一致", item.batchID)
		}
	}
	return nil
}

func (d *Database) VerifyBatchEvidence(ctx context.Context, batchID string) error {
	records, err := d.Evidence(ctx, batchID)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return fmt.Errorf("批次没有证据记录")
	}
	return evidence.VerifyChain(records)
}

func (d *Database) verifySnapshots(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, `SELECT batch_id, revision, payload FROM aggregate_snapshots ORDER BY batch_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var batchID string
		var revision int64
		var payload []byte
		if err := rows.Scan(&batchID, &revision, &payload); err != nil {
			return err
		}
		var envelope struct {
			BatchID  string          `json:"batch_id"`
			Revision int64           `json:"revision"`
			Status   workflow.Status `json:"status"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return fmt.Errorf("批次 %s 快照不是有效 JSON: %w", batchID, err)
		}
		if envelope.BatchID != batchID || envelope.Revision != revision || envelope.Status == "" {
			return fmt.Errorf("批次 %s 快照键、revision 或状态与索引不一致", batchID)
		}
	}
	return rows.Err()
}

func (d *Database) verifyCommandResults(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, `SELECT request_id, batch_id, response FROM command_results ORDER BY request_id`)
	if err != nil {
		return err
	}
	type commandRow struct {
		requestID, batchID string
		response           []byte
	}
	pending := make([]commandRow, 0)
	for rows.Next() {
		var item commandRow
		if err := rows.Scan(&item.requestID, &item.batchID, &item.response); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cache := make(map[string][]workflow.EvidenceRecord)
	for _, item := range pending {
		records, ok := cache[item.batchID]
		if !ok {
			records, err = d.Evidence(ctx, item.batchID)
			if err != nil {
				return fmt.Errorf("批次 %s 证据记录读取失败: %w", item.batchID, err)
			}
			cache[item.batchID] = records
		}
		if err := verifyResponseAgainstEvidence(item.requestID, item.batchID, item.response, records); err != nil {
			return err
		}
	}
	return nil
}

// verifyResponseAgainstEvidence deterministically binds a stored command
// response to the immutable evidence chain. The response must reference the
// record digest of the evidence event produced by the same request, and its
// business result must hash to that evidence record's payload digest. Any
// tamper of the response body diverges from the evidence event and fails.
func verifyResponseAgainstEvidence(requestID, batchID string, response []byte, records []workflow.EvidenceRecord) error {
	if !json.Valid(response) {
		return fmt.Errorf("request_id %s 的幂等响应不是有效 JSON", requestID)
	}
	var envelope struct {
		BatchID        string          `json:"batch_id"`
		Revision      int64           `json:"revision"`
		Status        workflow.Status `json:"status"`
		Event         string          `json:"event"`
		Result        json.RawMessage `json:"result"`
		EvidenceDigest string         `json:"evidence_digest"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		return fmt.Errorf("request_id %s 的幂等响应无效: %w", requestID, err)
	}
	if envelope.BatchID != batchID || envelope.Revision < 1 || envelope.Status == "" || envelope.Event == "" {
		return fmt.Errorf("request_id %s 的幂等响应与批次索引不一致", requestID)
	}
	if len(envelope.Result) == 0 || len(envelope.EvidenceDigest) != 64 {
		return fmt.Errorf("request_id %s 的幂等响应缺少业务结果或证据摘要", requestID)
	}
	var match *workflow.EvidenceRecord
	for index := range records {
		if records[index].RecordDigest == envelope.EvidenceDigest {
			match = &records[index]
			break
		}
	}
	if match == nil {
		return fmt.Errorf("request_id %s 的幂等响应引用的证据摘要不在批次 %s 的证据链中", requestID, batchID)
	}
	resultDigest, err := canonicalDigest(envelope.Result)
	if err != nil {
		return fmt.Errorf("request_id %s 的幂等响应业务结果规范化失败: %w", requestID, err)
	}
	payloadDigest, err := canonicalDigest(match.Payload)
	if err != nil {
		return fmt.Errorf("request_id %s 的对应证据事件载荷规范化失败: %w", requestID, err)
	}
	if resultDigest != payloadDigest {
		return fmt.Errorf("request_id %s 的幂等响应业务结果与对应证据事件的载荷摘要不一致", requestID)
	}
	if match.Kind != envelope.Event {
		return fmt.Errorf("request_id %s 的幂等响应事件与对应证据记录类型不一致", requestID)
	}
	return nil
}

// canonicalDigest returns the SHA-256 hex digest of the canonical JSON form
// of the supplied value. JSON objects produced by encoding/json already use
// sorted keys, so re-encoding any decoded value yields a stable digest that
// is independent of field ordering and whitespace in the stored bytes.
func canonicalDigest(value json.RawMessage) (string, error) {
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
