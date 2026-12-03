package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed migrations/lionsql_sp/*.sql
var lionsqlSPFS embed.FS

// RunTDSProcedures connects to a LionSQL TDS endpoint and idempotently installs
// or updates all embedded T-SQL Stored Procedures.
func RunTDSProcedures(ctx context.Context, dsn string) error {
	db, err := sql.Open("sqlserver", dsn)
	if err != nil {
		return fmt.Errorf("failed to open lionsql tds connection: %w", err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("lionsql tds ping failed: %w", err)
	}

	return BootstrapTDSProceduresWithDB(ctx, db)
}

// BootstrapTDSProceduresWithDB executes embedded T-SQL Stored Procedure batches
// against an existing TDS *sql.DB connection.
func BootstrapTDSProceduresWithDB(ctx context.Context, db *sql.DB) error {
	entries, err := fs.ReadDir(lionsqlSPFS, "migrations/lionsql_sp")
	if err != nil {
		return fmt.Errorf("failed to read embedded lionsql_sp directory: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		raw, err := fs.ReadFile(lionsqlSPFS, "migrations/lionsql_sp/"+entry.Name())
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", entry.Name(), err)
		}

		for idx, batch := range splitTSQLBatches(string(raw)) {
			if _, err := db.ExecContext(ctx, batch); err != nil {
				return fmt.Errorf("failed to execute %s batch #%d: %w", entry.Name(), idx+1, err)
			}
		}
	}

	return nil
}

// splitTSQLBatches splits a T-SQL script by standalone "GO" batch separator lines.
func splitTSQLBatches(script string) []string {
	lines := strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n")
	var batches []string
	var cur strings.Builder

	for _, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "GO") {
			if stmt := strings.TrimSpace(cur.String()); stmt != "" {
				batches = append(batches, stmt)
			}
			cur.Reset()
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
	}

	if stmt := strings.TrimSpace(cur.String()); stmt != "" {
		batches = append(batches, stmt)
	}

	return batches
}
