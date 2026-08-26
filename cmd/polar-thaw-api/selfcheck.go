package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func performSelfCheck(addr string) error {
	baseURL := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}
	now := time.Now().UTC().Truncate(time.Second)
	batchID := "SELF-CHECK-001"
	post := func(path, role string, body any, expectedStatus int) (map[string]any, error) {
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		request, err := http.NewRequest(http.MethodPost, baseURL+path, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Lab-Role", role)
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		if response.StatusCode != expectedStatus {
			return nil, fmt.Errorf("自检请求 %s 返回 %d: %s", path, response.StatusCode, string(responseBody))
		}
		var decoded map[string]any
		if err := json.Unmarshal(responseBody, &decoded); err != nil {
			return nil, err
		}
		return decoded, nil
	}
	batchPath := "/v1/ice-core-batches/" + batchID
	if _, err := post("/v1/ice-core-batches", "sample-custodian", map[string]any{"request_id": "self-01-register", "batch_id": batchID, "collection_site": "Dome-C", "core_depth_m": 1280.5, "collected_at": now.Add(-24 * time.Hour), "custodian": "custodian-self", "storage_temperature_c": -25.0, "contamination_baseline_ppb": 1.0}, http.StatusCreated); err != nil {
		return err
	}
	if _, err := post(batchPath+"/risk-assessments", "platform-supervisor", map[string]any{"request_id": "self-02-risk", "expected_revision": 1, "handling_transfers": 1, "visible_fractures": 0, "packaging_intact": true, "assessor_id": "risk-self"}, http.StatusOK); err != nil {
		return err
	}
	plan := map[string]any{"protocol_version": "PTP-1.0", "window_start": now.Add(time.Hour), "window_end": now.Add(3 * time.Hour), "instrument_set": []string{"thermometer-1"}, "operator_id": "operator-self", "target_temperature_c": 4.0, "max_duration_minutes": 120, "controls": []string{"blank-control"}}
	if _, err := post(batchPath+"/thaw-plans", "experiment-engineer", map[string]any{"request_id": "self-03-plan", "expected_revision": 2, "experiment_id": "EXP-SELF-001", "plan": plan, "submitted_by": "operator-self"}, http.StatusOK); err != nil {
		return err
	}
	if _, err := post(batchPath+"/plan-decisions", "platform-supervisor", map[string]any{"request_id": "self-04-approve", "expected_revision": 3, "decision": "approve", "reviewer_id": "supervisor-self", "notes": "方案与风险限制一致", "restrictions": []string{}}, http.StatusOK); err != nil {
		return err
	}
	calibration := map[string]any{"instrument_id": "thermometer-1", "calibrated_at": now.Add(-time.Hour), "valid_until": now.Add(24 * time.Hour), "certificate": "CERT-SELF-001"}
	readiness := map[string]any{"checked_at": now, "calibrations": []any{calibration}, "environment_temperature_c": 18.0, "environment_humidity_percent": 35.0, "clean_bench_particles": 10, "operator_id": "operator-self", "qualification_id": "QUAL-SELF-001", "qualification_valid_until": now.Add(24 * time.Hour)}
	if _, err := post(batchPath+"/readiness-gates", "quality-reviewer", map[string]any{"request_id": "self-05-gate", "expected_revision": 4, "evidence": readiness, "submitted_by": "gate-self"}, http.StatusOK); err != nil {
		return err
	}
	observation := map[string]any{"observation_id": "OBS-SELF-001", "step": "final-aliquot", "recorded_at": now.Add(2 * time.Hour), "elapsed_minutes": 60, "temperature_c": 4.0, "contamination_ppb": 1.2, "aliquots": []any{map[string]any{"aliquot_id": "ALQ-SELF-001", "volume_ml": 25.0, "container": "sterile-vial"}}, "notes": "受控解冻完成", "final": true}
	if _, err := post(batchPath+"/observations", "experiment-engineer", map[string]any{"request_id": "self-06-observation", "expected_revision": 5, "observation": observation, "recorded_by": "operator-self"}, http.StatusOK); err != nil {
		return err
	}
	if _, err := post(batchPath+"/reviews", "quality-reviewer", map[string]any{"request_id": "self-07-review", "expected_revision": 6, "decision": "release", "reviewer_id": "independent-self", "opinion": "门禁、测量与异常闭环符合放行要求", "signature": "sha256:self-check-signature"}, http.StatusOK); err != nil {
		return err
	}
	response, err := client.Get(baseURL + batchPath + "/archive")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var archiveResponse struct {
		Verified bool   `json:"verified"`
		Digest   string `json:"archive_digest"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&archiveResponse) != nil || !archiveResponse.Verified || len(archiveResponse.Digest) != 64 {
		return fmt.Errorf("自检档案校验失败")
	}
	return nil
}
