package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	duckdb "github.com/marcboeker/go-duckdb/v2"
	_ "modernc.org/sqlite"
)

var tables = []string{"railway_credentials", "template_snapshots", "payouts", "auto_withdraw_settings", "notification_targets"}

func main() {
	source := os.Getenv("DB_PATH")
	target, ok := strings.CutPrefix(os.Getenv("DATABASE_URL"), "sqlite://")
	if source == "" || !ok {
		log.Fatal("import-duckdb: set DB_PATH to the DuckDB file and DATABASE_URL to a sqlite:/// URL")
	}
	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		return
	}

	if err := run(context.Background(), source, target); err != nil {
		log.Fatalf("import-duckdb: %v", err)
	}
}

func run(ctx context.Context, source, target string) error {
	dst, err := sql.Open("sqlite", target+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return err
	}
	defer dst.Close()

	var existing int
	if err := dst.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM railway_credentials) + (SELECT count(*) FROM template_snapshots)`).Scan(&existing); err != nil {
		return fmt.Errorf("check %s: %w", target, err)
	}
	if existing > 0 {
		log.Printf("import-duckdb: %s already has data, leaving %s alone", target, source)
		return nil
	}

	src, err := sql.Open("duckdb", source)
	if err != nil {
		return err
	}
	defer src.Close()

	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range tables {
		copied, err := copyTable(ctx, src, tx, table)
		if err != nil {
			return fmt.Errorf("copy %s: %w", table, err)
		}
		log.Printf("import-duckdb: copied %d rows of %s", copied, table)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := src.Close(); err != nil {
		return err
	}

	for _, path := range []string{source, source + ".wal"} {
		if err := os.Rename(path, path+".imported"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	return nil
}

func copyTable(ctx context.Context, src *sql.DB, dst *sql.Tx, table string) (int, error) {
	sourceColumns, err := columns(ctx, src, `SELECT column_name FROM information_schema.columns WHERE table_name = ?`, table)
	if err != nil {
		return 0, err
	}
	if len(sourceColumns) == 0 {
		return 0, nil
	}
	targetColumns, err := columns(ctx, dst, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return 0, err
	}
	required, err := requiredZeroValues(ctx, dst, table)
	if err != nil {
		return 0, err
	}
	shared := slices.DeleteFunc(sourceColumns, func(column string) bool { return !slices.Contains(targetColumns, column) })

	list := strings.Join(shared, ", ")
	rows, err := src.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s", list, table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(shared)), ", ")
	insert, err := dst.PrepareContext(ctx, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table, list, placeholders))
	if err != nil {
		return 0, err
	}
	defer insert.Close()

	copied := 0
	for rows.Next() {
		values := make([]any, len(shared))
		pointers := make([]any, len(shared))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return copied, err
		}
		for i, value := range values {
			zero, isRequired := required[shared[i]]
			if value == nil && isRequired {
				value = zero
			}
			values[i] = sqliteValue(value)
		}
		if _, err := insert.ExecContext(ctx, values...); err != nil {
			return copied, err
		}
		copied++
	}

	return copied, rows.Err()
}

func columns(ctx context.Context, conn interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query, table string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, rows.Err()
}

func requiredZeroValues(ctx context.Context, dst *sql.Tx, table string) (map[string]any, error) {
	rows, err := dst.QueryContext(ctx, `SELECT name, upper(type) FROM pragma_table_info(?) WHERE "notnull" = 1`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	zeros := map[string]any{}
	for rows.Next() {
		var name, columnType string
		if err := rows.Scan(&name, &columnType); err != nil {
			return nil, err
		}
		switch {
		case strings.Contains(columnType, "INT"), strings.Contains(columnType, "BOOL"):
			zeros[name] = int64(0)
		case strings.Contains(columnType, "REAL"), strings.Contains(columnType, "DOUB"), strings.Contains(columnType, "FLOA"):
			zeros[name] = float64(0)
		case strings.Contains(columnType, "DATE"), strings.Contains(columnType, "TIME"):
			zeros[name] = time.Time{}
		default:
			zeros[name] = ""
		}
	}

	return zeros, rows.Err()
}

func sqliteValue(value any) any {
	switch v := value.(type) {
	case time.Time:
		return v.UTC().Truncate(time.Microsecond).Format("2006-01-02 15:04:05.999999999")
	case duckdb.Decimal:
		return v.Float64()
	default:
		return v
	}
}
