package repository

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

func parseMigrationPrefix(filename string) (int64, bool) {
	idx := strings.IndexByte(filename, '_')
	if idx <= 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(filename[:idx], 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// RunMigrations menjalankan seluruh file *.up.sql secara berurutan dan mencatat riwayatnya
// pada tabel engcoach_schema_migrations (kompatibel dengan database yang sudah punya schema_migrations BIGINT).
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, dir string) error {
	if pool == nil {
		return fmt.Errorf("database pool nil")
	}

	if _, err := pool.Exec(ctx, `
        CREATE TABLE IF NOT EXISTS engcoach_schema_migrations (
            version TEXT PRIMARY KEY,
            applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
        )
    `); err != nil {
		return fmt.Errorf("gagal membuat tabel engcoach_schema_migrations: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("gagal membaca direktori migrasi %s: %w", dir, err)
	}

	var upFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".up.sql") {
			upFiles = append(upFiles, name)
		}
	}
	sort.Strings(upFiles)

	// Jika database lama memiliki tabel schema_migrations (versi BIGINT dari golang-migrate),
	// sinkronkan versi yang sudah sukses dijalankan agar tidak dieksekusi ulang.
	legacyApplied := make(map[int64]bool)
	var hasLegacy bool
	_ = pool.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1 FROM information_schema.tables
            WHERE table_schema = 'public' AND table_name = 'schema_migrations'
        )
    `).Scan(&hasLegacy)
	if hasLegacy {
		rows, qErr := pool.Query(ctx, `SELECT version FROM schema_migrations WHERE dirty = FALSE`)
		if qErr == nil {
			for rows.Next() {
				var ver int64
				if scanErr := rows.Scan(&ver); scanErr == nil {
					legacyApplied[ver] = true
				}
			}
			rows.Close()
		}
	}

	for _, name := range upFiles {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM engcoach_schema_migrations WHERE version = $1)`, name).Scan(&exists); err != nil {
			return fmt.Errorf("gagal cek status migrasi %s: %w", name, err)
		}
		if exists {
			continue
		}

		if prefix, ok := parseMigrationPrefix(name); ok && legacyApplied[prefix] {
			if _, err := pool.Exec(ctx, `
                INSERT INTO engcoach_schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING
            `, name); err != nil {
				return fmt.Errorf("gagal sinkronisasi riwayat migrasi %s: %w", name, err)
			}
			continue
		}

		fullPath := filepath.Join(dir, name)
		rawBytes, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("gagal membaca file migrasi %s: %w", name, err)
		}

		// Hapus UTF-8 BOM jika ada
		sqlText := strings.TrimPrefix(string(rawBytes), "\uFEFF")
		if strings.TrimSpace(sqlText) == "" {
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

		if _, err := tx.Exec(ctx, `INSERT INTO engcoach_schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("gagal mencatat migrasi %s: %w", name, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("gagal commit migrasi %s: %w", name, err)
		}
	}

	return nil
}
