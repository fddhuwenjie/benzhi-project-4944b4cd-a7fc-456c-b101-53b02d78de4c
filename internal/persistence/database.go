package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"polar-thaw/internal/workflow"
)

type Database struct {
	db              *sql.DB
	evidenceMu      sync.Mutex
	evidenceRows    []workflow.EvidenceRecord
	evidencePayload []byte
}

func Open(path string) (*Database, error) {
	if strings.TrimSpace(path) == "" {
		path = "polar-thaw.db"
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化 SQLite 模式: %w", err)
	}
	store := &Database{db: db}
	if err := store.VerifyIntegrity(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (d *Database) Close() error { return d.db.Close() }
