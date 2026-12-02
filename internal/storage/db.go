package storage

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store wraps SQLite persistence for vigir.
type Store struct {
	db *sql.DB
}

// Open initializes the SQLite database at dbPath, enables WAL mode, and applies embedded migrations.
func Open(dbPath string) (*Store, error) {
	var dsn string
	if dbPath == ":memory:" || strings.HasPrefix(dbPath, "file:") {
		dsn = dbPath
	} else {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
		dsn = fmt.Sprintf(
			"file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)",
			filepath.ToSlash(dbPath),
		)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single connection eliminates SQLITE_BUSY contention on concurrent writes while keeping idle RAM minimal.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if dbPath == ":memory:" {
		if _, err := db.Exec(`PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("configure memory sqlite: %w", err)
		}
	}

	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return s, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB exposes the underlying *sql.DB for diagnostics or tests.
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
	`); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return err
	}

	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)

	if _, err := s.db.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
		return err
	}
	defer func() {
		_, _ = s.db.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	for _, name := range files {
		var exists int
		err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, name).Scan(&exists)
		if err != nil {
			return err
		}
		if exists > 0 {
			continue
		}

		content, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return err
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(content)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}

	return nil
}

// PruneHistory deletes check_results older than retentionDays and returns the number of removed rows.
func (s *Store) PruneHistory(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays < 1 {
		retentionDays = 1
	}
	cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	res, err := s.db.ExecContext(ctx, `DELETE FROM check_results WHERE checked_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// GetSettings retrieves persisted runtime settings, falling back to defaultRetentionDays.
func (s *Store) GetSettings(ctx context.Context, defaultRetentionDays int) (model.AppSettings, error) {
	settings := model.AppSettings{RetentionDays: defaultRetentionDays}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return settings, err
	}
	defer rows.Close()

	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return settings, err
		}
		switch k {
		case "retention_days":
			if n, convErr := strconv.Atoi(v); convErr == nil && n >= 1 {
				settings.RetentionDays = n
			}
		case "probe_cpu_threshold":
			if f, convErr := strconv.ParseFloat(v, 64); convErr == nil && f >= 0 {
				settings.ProbeCPUThreshold = f
			}
		case "probe_memory_threshold":
			if f, convErr := strconv.ParseFloat(v, 64); convErr == nil && f >= 0 {
				settings.ProbeMemoryThreshold = f
			}
		case "probe_disk_threshold":
			if f, convErr := strconv.ParseFloat(v, 64); convErr == nil && f >= 0 {
				settings.ProbeDiskThreshold = f
			}
		}
	}
	return settings, rows.Err()
}

// UpdateSettings persists runtime settings.
func (s *Store) UpdateSettings(ctx context.Context, settings model.AppSettings) error {
	if settings.RetentionDays < 1 {
		return fmt.Errorf("retention_days must be >= 1")
	}
	for name, thr := range map[string]float64{
		"probe_cpu_threshold":    settings.ProbeCPUThreshold,
		"probe_memory_threshold": settings.ProbeMemoryThreshold,
		"probe_disk_threshold":   settings.ProbeDiskThreshold,
	} {
		if thr < 0 || thr > 100 {
			return fmt.Errorf("%s must be between 0 and 100", name)
		}
	}

	pairs := map[string]string{
		"retention_days":         strconv.Itoa(settings.RetentionDays),
		"probe_cpu_threshold":    strconv.FormatFloat(settings.ProbeCPUThreshold, 'f', 2, 64),
		"probe_memory_threshold": strconv.FormatFloat(settings.ProbeMemoryThreshold, 'f', 2, 64),
		"probe_disk_threshold":   strconv.FormatFloat(settings.ProbeDiskThreshold, 'f', 2, 64),
	}
	for k, v := range pairs {
		if _, err := s.db.ExecContext(ctx, `
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, k, v); err != nil {
			return err
		}
	}
	return nil
}
