package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/workflow"
)

func (d *Database) Evidence(ctx context.Context, batchID string) ([]workflow.EvidenceRecord, error) {
	d.evidenceMu.Lock()
	defer d.evidenceMu.Unlock()
	d.evidenceRows = d.evidenceRows[:0]
	d.evidencePayload = d.evidencePayload[:0]
	rows, err := d.db.QueryContext(ctx, `SELECT evidence_id, experiment_id, kind, payload, payload_digest, submitted_by, submitted_at, previous_digest, record_digest, archive_state FROM evidence_index WHERE batch_id = ? ORDER BY sequence`, batchID)
	if err != nil {
		return nil, fmt.Errorf("读取证据索引: %w", err)
	}
	defer rows.Close()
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
		payloadStart := len(d.evidencePayload)
		d.evidencePayload = append(d.evidencePayload, record.Payload...)
		record.Payload = d.evidencePayload[payloadStart:len(d.evidencePayload)]
		d.evidenceRows = append(d.evidenceRows, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return d.evidenceRows, nil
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
	defer rows.Close()
	for rows.Next() {
		var requestID, batchID string
		var response []byte
		if err := rows.Scan(&requestID, &batchID, &response); err != nil {
			return err
		}
		var envelope struct {
			BatchID  string          `json:"batch_id"`
			Revision int64           `json:"revision"`
			Status   workflow.Status `json:"status"`
			Event    string          `json:"event"`
		}
		if err := json.Unmarshal(response, &envelope); err != nil {
			return fmt.Errorf("request_id %s 的幂等响应无效: %w", requestID, err)
		}
		if envelope.BatchID != batchID || envelope.Revision < 1 || envelope.Status == "" || envelope.Event == "" {
			return fmt.Errorf("request_id %s 的幂等响应与批次索引不一致", requestID)
		}
	}
	return rows.Err()
}
