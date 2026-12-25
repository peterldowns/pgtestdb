// Package sessionlock provides support for application-level distributed locks
// via advisory locks in PostgreSQL.
//
// - https://www.postgresql.org/docs/current/explicit-locking.html#ADVISORY-LOCKS
// - https://samu.space/distributed-locking-with-postgres-advisory-locks/
package sessionlock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
)

// IDPrefix is prepended to any given lock name when computing the integer lock
// ID, to help prevent collisions with other clients that may be acquiring their
// own locks.
const IDPrefix string = "sessionlock-"

// ID consistently hashes a string to a 64-bit signed integer that can be used
// with pg_advisory_lock() and pg_advisory_unlock().
func ID(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(IDPrefix))
	_, _ = h.Write([]byte(name))
	return int64(h.Sum64())
}

// With opens a connection to the `db`, acquires a session-scoped advisory lock,
// calls `cb` with that connection, and releases the advisory lock before
// closing the connection.
func With(ctx context.Context, db *sql.DB, lockName string, cb func(*sql.Conn) error) (final error) {
	id := ID(lockName)

	// Uses a *sql.Conn here to guarantee that lock() and unlock() happen in the
	// same session.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("sessionlock(%s) failed to open conn: %w", lockName, err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			final = errors.Join(final, fmt.Errorf("sessionlock(%s) failed to close conn: %w", lockName, err))
		}
	}()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", id); err != nil {
		return fmt.Errorf("sessionlock(%s) failed to lock: %w", lockName, err)
	}
	defer func() {
		unlockCtx := context.WithoutCancel(ctx)
		if _, err := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", id); err != nil {
			final = errors.Join(final, fmt.Errorf("sessionlock(%s) failed to unlock: %w", lockName, err))
		}
	}()
	return cb(conn)
}
