package commandevidencebinding

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"polar-thaw/internal/evidence"
	"polar-thaw/internal/persistence"
	"polar-thaw/internal/workflow"
)

func TestOpenRejectsIdempotentResponseNotBoundToEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "command.db")
	store, err := persistence.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	service := workflow.NewService(store, evidence.Builder{})
	input := workflow.RegisterInput{RequestID: "reg", BatchID: "B-COMMAND", CollectionSite: "A", CoreDepthM: 1, CollectedAt: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC), Custodian: "custodian", StorageTemperatureC: -25, ContaminationBaseline: 1}
	if _, err := service.Register(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	var response []byte
	if err := admin.QueryRow(`SELECT response FROM command_results WHERE request_id = ?`, input.RequestID).Scan(&response); err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(response, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["result"] = map[string]any{"baseline_frozen": false, "forged": true}
	response, err = json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`UPDATE command_results SET response = ? WHERE request_id = ?`, response, input.RequestID); err != nil {
		t.Fatal(err)
	}
	if err := admin.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := persistence.Open(path)
	if err == nil {
		reopened.Close()
		t.Fatal("启动完整性检查接受了与证据载荷不一致的幂等响应")
	}
}
