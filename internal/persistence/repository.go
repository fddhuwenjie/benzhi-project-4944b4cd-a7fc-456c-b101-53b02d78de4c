package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/workflow"
)

func (d *Database) Get(ctx context.Context, batchID string) (workflow.Snapshot, error) {
	var snapshot workflow.Snapshot
	snapshot.BatchID = batchID
	err := d.db.QueryRowContext(ctx, `SELECT revision, payload FROM aggregate_snapshots WHERE batch_id = ?`, batchID).Scan(&snapshot.Revision, &snapshot.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return workflow.Snapshot{}, workflow.ErrNotFound
	}
	if err != nil {
		return workflow.Snapshot{}, fmt.Errorf("读取批次快照: %w", err)
	}
	return snapshot, nil
}

func (d *Database) FindRequest(ctx context.Context, requestID string) (string, []byte, bool, error) {
	var fingerprint string
	var response []byte
	var batchID string
	err := d.db.QueryRowContext(ctx, `SELECT fingerprint, response, batch_id FROM command_results WHERE request_id = ?`, requestID).Scan(&fingerprint, &response, &batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, fmt.Errorf("读取幂等结果: %w", err)
	}
	records, err := d.Evidence(ctx, batchID)
	if err != nil {
		return "", nil, false, fmt.Errorf("校验幂等结果证据: %w", err)
	}
	if err := verifyResponseAgainstEvidence(requestID, batchID, response, records); err != nil {
		return "", nil, false, err
	}
	return fingerprint, response, true, nil
}

func (d *Database) Archived(ctx context.Context, batchID string) (workflow.SealedArchive, error) {
	var result workflow.SealedArchive
	var sealedAt string
	err := d.db.QueryRowContext(ctx, `SELECT batch_id, final_revision, body, archive_digest, evidence_count, chain_head, decision, sealed_at FROM sealed_archives WHERE batch_id = ?`, batchID).Scan(&result.BatchID, &result.FinalRevision, &result.Body, &result.Digest, &result.EvidenceCount, &result.ChainHead, &result.Decision, &sealedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return workflow.SealedArchive{}, workflow.ErrNotFound
	}
	if err != nil {
		return workflow.SealedArchive{}, fmt.Errorf("读取封存档案: %w", err)
	}
	result.SealedAt, err = time.Parse(time.RFC3339Nano, sealedAt)
	return result, err
}

func (d *Database) Commit(ctx context.Context, change workflow.Commit) (result workflow.CommitResult, err error) {
	if change.BatchID == "" || change.RequestID == "" || len(change.RequestFingerprint) != 64 || change.EventKind == "" || change.Actor == "" || change.OccurredAt.IsZero() || !json.Valid(change.Snapshot) || !json.Valid(change.EventPayload) || !json.Valid(change.Response) {
		return result, fmt.Errorf("提交内容缺少必填字段或包含无效 JSON")
	}
	if change.NewRevision != change.ExpectedRevision+1 {
		return result, fmt.Errorf("%w: 新 revision 必须连续递增", workflow.ErrConflict)
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("开始事务: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	var existingFingerprint string
	var existingResponse []byte
	lookupErr := tx.QueryRowContext(ctx, `SELECT fingerprint, response FROM command_results WHERE request_id = ?`, change.RequestID).Scan(&existingFingerprint, &existingResponse)
	if lookupErr == nil {
		if existingFingerprint != change.RequestFingerprint {
			return result, workflow.ErrRequestReuse
		}
		if err = tx.Rollback(); err != nil {
			return result, err
		}
		return workflow.CommitResult{Response: existingResponse, Replay: true}, nil
	}
	if !errors.Is(lookupErr, sql.ErrNoRows) {
		return result, lookupErr
	}
	if change.ExpectedRevision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO aggregate_snapshots(batch_id, revision, payload, updated_at) VALUES(?, ?, ?, ?)`, change.BatchID, change.NewRevision, change.Snapshot, change.OccurredAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return result, fmt.Errorf("创建批次快照: %w", workflow.ErrConflict)
		}
	} else {
		var update sql.Result
		update, err = tx.ExecContext(ctx, `UPDATE aggregate_snapshots SET revision = ?, payload = ?, updated_at = ? WHERE batch_id = ? AND revision = ?`, change.NewRevision, change.Snapshot, change.OccurredAt.UTC().Format(time.RFC3339Nano), change.BatchID, change.ExpectedRevision)
		if err != nil {
			return result, err
		}
		rows, rowsErr := update.RowsAffected()
		if rowsErr != nil {
			return result, rowsErr
		}
		if rows != 1 {
			return result, workflow.ErrConflict
		}
	}
	previous := ""
	previousErr := tx.QueryRowContext(ctx, `SELECT record_digest FROM evidence_index WHERE batch_id = ? ORDER BY sequence DESC LIMIT 1`, change.BatchID).Scan(&previous)
	if previousErr != nil && !errors.Is(previousErr, sql.ErrNoRows) {
		return result, previousErr
	}
	record, err := evidence.BuildRecord(evidence.RecordInput{BatchID: change.BatchID, ExperimentID: change.ExperimentID, Kind: change.EventKind, Payload: change.EventPayload, SubmittedBy: change.Actor, SubmittedAt: change.OccurredAt, PreviousDigest: previous})
	if err != nil {
		return result, err
	}
	if change.EventKind == "review.release" || change.EventKind == "review.reject" {
		record.ArchiveState = "sealed"
		if _, err = tx.ExecContext(ctx, `UPDATE evidence_index SET archive_state = 'sealed' WHERE batch_id = ?`, change.BatchID); err != nil {
			return result, fmt.Errorf("封存历史证据: %w", err)
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO evidence_index(evidence_id, batch_id, experiment_id, kind, payload, payload_digest, submitted_by, submitted_at, previous_digest, record_digest, archive_state) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, record.EvidenceID, record.BatchID, record.ExperimentID, record.Kind, record.Payload, record.PayloadDigest, record.SubmittedBy, record.SubmittedAt.Format(time.RFC3339Nano), record.PreviousDigest, record.RecordDigest, record.ArchiveState)
	if err != nil {
		return result, fmt.Errorf("写入证据索引: %w", err)
	}
	if change.EventKind == "review.release" || change.EventKind == "review.reject" {
		rows, queryErr := tx.QueryContext(ctx, `SELECT evidence_id, experiment_id, kind, payload, payload_digest, submitted_by, submitted_at, previous_digest, record_digest, archive_state FROM evidence_index WHERE batch_id = ? ORDER BY sequence`, change.BatchID)
		if queryErr != nil {
			return result, queryErr
		}
		records := make([]workflow.EvidenceRecord, 0)
		for rows.Next() {
			var item workflow.EvidenceRecord
			var submittedAt string
			item.BatchID = change.BatchID
			if scanErr := rows.Scan(&item.EvidenceID, &item.ExperimentID, &item.Kind, &item.Payload, &item.PayloadDigest, &item.SubmittedBy, &submittedAt, &item.PreviousDigest, &item.RecordDigest, &item.ArchiveState); scanErr != nil {
				rows.Close()
				return result, scanErr
			}
			item.SubmittedAt, err = time.Parse(time.RFC3339Nano, submittedAt)
			if err != nil {
				rows.Close()
				return result, err
			}
			records = append(records, item)
		}
		if err = rows.Close(); err != nil {
			return result, err
		}
		var batch workflow.IceCoreBatch
		if err = json.Unmarshal(change.Snapshot, &batch); err != nil {
			return result, err
		}
		body, digest, buildErr := (evidence.Builder{}).BuildArchive(batch, records)
		if buildErr != nil {
			return result, fmt.Errorf("构建封存档案: %w", buildErr)
		}
		decision := ""
		if batch.Decision != nil {
			decision = batch.Decision.Decision
			batch.Decision.ArchiveDigest = digest
			updatedSnapshot, marshalErr := json.Marshal(batch)
			if marshalErr != nil {
				return result, marshalErr
			}
			if _, err = tx.ExecContext(ctx, `UPDATE aggregate_snapshots SET payload = ? WHERE batch_id = ? AND revision = ?`, updatedSnapshot, change.BatchID, change.NewRevision); err != nil {
				return result, err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sealed_archives(batch_id, final_revision, body, archive_digest, evidence_count, chain_head, decision, sealed_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, change.BatchID, change.NewRevision, body, digest, len(records), record.RecordDigest, decision, change.OccurredAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return result, fmt.Errorf("持久化封存档案: %w", err)
		}
	}
	response := append([]byte(nil), change.Response...)
	var responseObject map[string]any
	if json.Unmarshal(response, &responseObject) == nil {
		responseObject["evidence_digest"] = record.RecordDigest
		response, _ = json.Marshal(responseObject)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO command_results(request_id, batch_id, fingerprint, response, created_at) VALUES(?, ?, ?, ?, ?)`, change.RequestID, change.BatchID, change.RequestFingerprint, response, change.OccurredAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return result, fmt.Errorf("写入幂等结果: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return result, fmt.Errorf("提交事务: %w", err)
	}
	return workflow.CommitResult{Response: response, EvidenceDigest: record.RecordDigest}, nil
}
