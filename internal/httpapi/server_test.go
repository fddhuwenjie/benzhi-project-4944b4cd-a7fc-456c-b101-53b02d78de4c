package httpapi_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"polar-thaw/internal/evidence"
	"polar-thaw/internal/httpapi"
	"polar-thaw/internal/persistence"
	"polar-thaw/internal/workflow"
)

func TestWriteRouteRequiresKnownRole(t *testing.T) {
	store, err := persistence.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := httpapi.New(workflow.NewService(store, evidence.Builder{}), slog.New(slog.NewTextHandler(io.Discard, nil)))
	request := httptest.NewRequest(http.MethodPost, "/v1/ice-core-batches", bytes.NewBufferString(`{}`))
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("缺少角色应返回 401，实际 %d", recorder.Code)
	}
	request = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recorder = httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("健康检查应可达，实际 %d", recorder.Code)
	}
}
