// Package withdb is a simplified way of creating test databases, used to test
// the internal packages that pgtestdb depends on.
package withdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/peterldowns/pgtestdb/internal/randid"
)

// WithDB is a helper for writing postgres-backed tests. It will:
// - connect to a local postgres server (see docker-compose.yml)
// - create a new, empty test database with a unique name
// - open a connection to that test database
// - run the `cb` function
// - remove the test database
//
// This is designed to be an internal helper for testing other database-related
// packages, and should not be relied upon externally.
func WithDB(ctx context.Context, driverName string, cb func(*sql.DB) error) (final error) {
	db, err := sql.Open(driverName, connectionString("postgres"))
	if err != nil {
		return fmt.Errorf("withdb(postgres) failed to open: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			err = fmt.Errorf("withdb(postgres) failed to close: %w", err)
			final = errors.Join(final, err)
		}
	}()

	testDBName, err := randid.Prefixed("test")
	if err != nil {
		return fmt.Errorf("withdb: random name failed: %w", err)
	}
	query := fmt.Sprintf(`CREATE DATABASE "%s"`, testDBName)
	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("withdb(%s) failed to create: %w", testDBName, err)
	}
	defer func() {
		dropCtx := context.WithoutCancel(ctx)
		query := fmt.Sprintf(`DROP DATABASE IF EXISTS "%s"`, testDBName)
		if _, err := db.ExecContext(dropCtx, query); err != nil {
			err = fmt.Errorf("withdb(%s) failed to drop: %w", testDBName, err)
			final = errors.Join(final, err)
		}
	}()

	testDB, err := sql.Open(driverName, connectionString(testDBName))
	if err != nil {
		return fmt.Errorf("withdb(%s) failed to open: %w", testDBName, err)
	}
	defer func() {
		if err := testDB.Close(); err != nil {
			err = fmt.Errorf("withdb(%s) failed to close: %w", testDBName, err)
			final = errors.Join(final, err)
		}
	}()
	return cb(testDB)
}

func connectionString(dbname string) string {
	return fmt.Sprintf("postgres://postgres:password@localhost:5433/%s?sslmode=disable", dbname)
}
