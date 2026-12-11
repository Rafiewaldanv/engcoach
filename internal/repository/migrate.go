package repository

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RunMigrations menjalankan seluruh file *.up.sql secara berurutan di dalam transaksi
// dan mencatatnya ke tabel schema_migrations. Mengembalikan error jika ada migrasi gagal.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, dir string) error {
	if pool == nil {
		return fmt.Errorf("database pool nil")
	}

	_, err := pool.Exec(ctx, `
        CREATE TABLE IF NOT EXISTS schema_migrations (
            version TEXT PRIMARY KEY,
            applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        );
    `)
	if err != nil {
		return fmt.Errorf("gagal membuat tabel schema_migrations: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("gagal membaca direktori migrasi %q: %w", dir, err)
	}

	var upFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".up.sql") {
			upFiles = append(upFiles, entry.Name())
		}
	}
	sort.Strings(upFiles)

	utf8BOM := []byte{0xEF, 0xBB, 0xBF}

	for _, name := range upFiles {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&exists); err != nil {
			return fmt.Errorf("gagal cek status migrasi %s: %w", name, err)
		}
		if exists {
			continue
		}

		fullPath := filepath.Join(dir, name)
		rawSQL, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("gagal membaca file migrasi %s: %w", name, err)
		}
		rawSQL = bytes.TrimPrefix(rawSQL, utf8BOM)
		sqlText := strings.TrimSpace(string(rawSQL))
		if sqlText == "" {
			continue
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("gagal memulai transaksi migrasi %s: %w", name, err)
		}

		if _, err := tx.Exec(ctx, sqlText); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("gagal mengeksekusi migrasi %s: %w", name, err)
		}

		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("gagal mencatat versi migrasi %s: %w", name, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("gagal commit migrasi %s: %w", name, err)
		}

		log.Printf("Migrasi database berhasil diterapkan: %s", name)
	}

	return nil
}
