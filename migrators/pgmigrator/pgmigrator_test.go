package pgmigrator_test

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/pgmigrate"
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/pgmigrator"
	"github.com/peterldowns/pgtestdb/migrators/pgmigrator/migrations"
)

func TestPGMigratorFromDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	dir := os.DirFS("migrations")
	pgm, err := pgmigrator.New(dir)
	assert.Nil(t, err)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, pgm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from public.pgmigrate_migrations order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats", lastAppliedMigration)
	})

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "select count(*) from cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "select count(*) from blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

func TestPGMigratorFromFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	pgm, err := pgmigrator.New(migrations.FS)
	assert.Nil(t, err)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, pgm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from public.pgmigrate_migrations order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats", lastAppliedMigration)
	})

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "select count(*) from cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "select count(*) from blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

func TestPGMigratorWithTableName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	pgm, err := pgmigrator.New(
		migrations.FS,
		pgmigrator.WithTableName("example_table_name"),
	)
	assert.Nil(t, err)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, pgm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from public.example_table_name order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats", lastAppliedMigration)
	})

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "select count(*) from cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "select count(*) from blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

type spyLogger struct {
	inner pgmigrate.Logger
	calls atomic.Int64
}

func (l *spyLogger) Log(ctx context.Context, level pgmigrate.LogLevel, msg string, fields ...pgmigrate.LogField) {
	l.calls.Add(1)
	if l.inner != nil {
		l.inner.Log(ctx, level, msg, fields...)
	}
}

func TestPGMigratorFromFSAndWithOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	logger := &spyLogger{inner: pgmigrate.NewTestLogger(t)}
	pgm, err := pgmigrator.New(
		migrations.FS,
		pgmigrator.WithTableName("example_table_name"),
		pgmigrator.WithLogger(logger),
	)
	assert.Nil(t, err)
	conf := pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	db := pgtestdb.New(t, conf, pgm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from public.example_table_name order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats", lastAppliedMigration)
	})

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "select count(*) from cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "select count(*) from blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)

	// Execute Migrate directly against a fresh empty database so the custom
	// logger invocation is verified even when pgtestdb reuses a cached template.
	emptyDB := pgtestdb.New(t, conf, pgtestdb.NoopMigrator{})
	assert.Nil(t, pgm.Migrate(ctx, emptyDB, conf))
	check.GreaterThan(t, logger.calls.Load(), int64(0))
	var directLastMigration string
	err = emptyDB.QueryRowContext(ctx, "select id from public.example_table_name order by applied_at desc limit 1").Scan(&directLastMigration)
	assert.Nil(t, err)
	check.Equal(t, "0002_cats", directLastMigration)
}

func TestPGMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("deterministic and disk matches embedded FS", func(t *testing.T) {
		t.Parallel()
		fromDisk, err := pgmigrator.New(os.DirFS("migrations"))
		assert.Nil(t, err)
		fromFS, err := pgmigrator.New(migrations.FS)
		assert.Nil(t, err)

		diskHash1, err := fromDisk.Hash()
		assert.Nil(t, err)
		diskHash2, err := fromDisk.Hash()
		assert.Nil(t, err)
		fsHash, err := fromFS.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, "", diskHash1)
		check.Equal(t, diskHash1, diskHash2)
		check.Equal(t, diskHash1, fsHash)
	})

	t.Run("sensitive to WithTableName", func(t *testing.T) {
		t.Parallel()
		mDefault, err := pgmigrator.New(migrations.FS)
		assert.Nil(t, err)
		mCustom, err := pgmigrator.New(migrations.FS, pgmigrator.WithTableName("custom_migrations"))
		assert.Nil(t, err)
		mOther, err := pgmigrator.New(migrations.FS, pgmigrator.WithTableName("other_migrations"))
		assert.Nil(t, err)

		hDefault, err := mDefault.Hash()
		assert.Nil(t, err)
		hCustom, err := mCustom.Hash()
		assert.Nil(t, err)
		hOther, err := mOther.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, hDefault, hCustom)
		check.NotEqual(t, hCustom, hOther)
	})

	t.Run("sensitive to migrations content", func(t *testing.T) {
		t.Parallel()
		fs1 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1 (id INT);")},
		}
		fs2 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t2 (id INT);")},
		}
		fs3 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1 (id INT);")},
			"0002_more.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t3 (id INT);")},
		}

		m1, err := pgmigrator.New(fs1)
		assert.Nil(t, err)
		m2, err := pgmigrator.New(fs2)
		assert.Nil(t, err)
		m3, err := pgmigrator.New(fs3)
		assert.Nil(t, err)

		h1, err := m1.Hash()
		assert.Nil(t, err)
		h2, err := m2.Hash()
		assert.Nil(t, err)
		h3, err := m3.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, h1, h2)
		check.NotEqual(t, h1, h3)
		check.NotEqual(t, h2, h3)
	})

	t.Run("logger does not affect hash", func(t *testing.T) {
		t.Parallel()
		mNoLogger, err := pgmigrator.New(migrations.FS)
		assert.Nil(t, err)
		mWithLogger, err := pgmigrator.New(migrations.FS, pgmigrator.WithLogger(pgmigrate.NewTestLogger(t)))
		assert.Nil(t, err)

		hNoLogger, err := mNoLogger.Hash()
		assert.Nil(t, err)
		hWithLogger, err := mWithLogger.Hash()
		assert.Nil(t, err)

		check.Equal(t, hNoLogger, hWithLogger)
	})
}
