package sessionlock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // pgx driver for postgres
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb/internal/withdb"
)

func TestID(t *testing.T) {
	t.Parallel()
	id1 := ID("alpha")
	id2 := ID("alpha")
	id3 := ID("beta")
	check.Equal(t, id1, id2)
	check.NotEqual(t, id1, id3)
}

func TestWithSessionLock(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	check.Nil(t, withdb.WithDB(ctx, "pgx", func(db *sql.DB) error {
		var counter int32
		var wg sync.WaitGroup

		for i := 0; i < 10; i++ {
			wg.Add(1)

			go func() {
				defer wg.Done()
				err := With(ctx, db, "test-with-session-lock", func(_ *sql.Conn) error {
					newCounter := atomic.AddInt32(&counter, 1)
					check.Equal(t, int32(1), newCounter)

					time.Sleep(time.Millisecond * 10)

					newCounter = atomic.AddInt32(&counter, -1)
					check.Equal(t, int32(0), newCounter)

					return nil
				})

				check.Nil(t, err)
			}()
		}
		wg.Wait()
		return nil
	}))
}

func TestWithReturnsErrorsFromCallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	check.Nil(t, withdb.WithDB(ctx, "pgx", func(db *sql.DB) error {
		expectedErr := errors.New("callback boom")
		err := With(ctx, db, "example", func(conn *sql.Conn) error {
			_, queryErr := conn.ExecContext(ctx, "select broken query")
			check.Error(t, queryErr)
			return expectedErr
		})
		check.True(t, errors.Is(err, expectedErr))
		return nil
	}))
}

func TestWithReturnsUnlockErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	check.Nil(t, withdb.WithDB(ctx, "pgx", func(db *sql.DB) error {
		err := With(ctx, db, "example", func(conn *sql.Conn) error {
			err := conn.Close()
			if !check.Nil(t, err) {
				return fmt.Errorf("inner: %w", err)
			}
			return nil
		})
		assert.NotEqual(t, nil, err)
		msgs := strings.Split(err.Error(), "\n")
		check.Equal(t, []string{
			"sessionlock(example) failed to unlock: sql: connection is already closed",
			"sessionlock(example) failed to close conn: sql: connection is already closed",
		}, msgs)
		return nil
	}))
}

func TestWithUnlocksEvenWhenContextCanceled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	check.Nil(t, withdb.WithDB(ctx, "pgx", func(db *sql.DB) error {
		cbCtx, cancel := context.WithCancel(ctx)
		err := With(cbCtx, db, "cancel-unlock-test", func(_ *sql.Conn) error {
			cancel()
			return context.Canceled
		})
		check.True(t, errors.Is(err, context.Canceled))
		// Verify the advisory lock was released despite the canceled context.
		var locked bool
		check.Nil(t, db.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", ID("cancel-unlock-test")).Scan(&locked))
		check.True(t, locked)
		return nil
	}))
}
