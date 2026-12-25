package bunmigrator_test

import (
	"context"
	"database/sql"
	"embed"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"
	"github.com/uptrace/bun"
	_ "github.com/uptrace/bun/driver/pgdriver"
	"github.com/uptrace/bun/migrate"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/bunmigrator"
)

//go:embed migrations/*.sql
var exampleFS embed.FS

//go:embed migrations
var rootedAboveFS embed.FS

func TestMigrateFromEmbeddedFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bm := bunmigrator.New("migrations", bunmigrator.WithFS(exampleFS))
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pg",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, bm)

	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var numMigrationsRan int
		err := db.QueryRowContext(ctx, "select count(*) from bun_migrations").Scan(&numMigrationsRan)
		assert.Nil(t, err)
		check.Equal(t, 2, numMigrationsRan)
	})

	var numUsers int
	err := db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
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

func TestMigrateFromDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bm := bunmigrator.New("migrations")
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pg",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, bm)

	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var numMigrationsRan int
		err := db.QueryRowContext(ctx, "select count(*) from bun_migrations").Scan(&numMigrationsRan)
		assert.Nil(t, err)
		check.Equal(t, 2, numMigrationsRan)
	})

	var numUsers int
	err := db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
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

func TestHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism across repeated calls", func(t *testing.T) {
		t.Parallel()
		bm := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
			bunmigrator.WithMigratorOpts(migrate.WithTableName("custom_migrations")),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		)
		first, err := bm.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, "", first)
		for i := 0; i < 10; i++ {
			again, err := bm.Hash()
			assert.Nil(t, err)
			assert.Equal(t, first, again)
		}
	})

	t.Run("different dir or files change hash", func(t *testing.T) {
		t.Parallel()
		dir1 := t.TempDir()
		dir2 := t.TempDir()
		assert.Nil(t, os.WriteFile(filepath.Join(dir1, "0001_init.up.sql"), []byte("CREATE TABLE a (id INT);"), 0o600))
		assert.Nil(t, os.WriteFile(filepath.Join(dir2, "0001_init.up.sql"), []byte("CREATE TABLE b (id INT);"), 0o600))

		h1, err := bunmigrator.New(dir1).Hash()
		assert.Nil(t, err)
		h2, err := bunmigrator.New(dir2).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, h1, h2)

		assert.Nil(t, os.WriteFile(filepath.Join(dir1, "0002_extra.up.sql"), []byte("CREATE TABLE c (id INT);"), 0o600))
		h1AfterAdd, err := bunmigrator.New(dir1).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, h1, h1AfterAdd)
	})

	t.Run("options affect hash", func(t *testing.T) {
		t.Parallel()
		baseHash, err := bunmigrator.New("migrations", bunmigrator.WithFS(rootedAboveFS)).Hash()
		assert.Nil(t, err)

		customTableHash, err := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(migrate.WithTableName("my_migrations")),
		).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, baseHash, customTableHash)

		customLocksHash, err := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(migrate.WithLocksTableName("my_locks")),
		).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, baseHash, customLocksHash)
		assert.NotEqual(t, customTableHash, customLocksHash)

		markAppliedHash, err := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(migrate.WithMarkAppliedOnSuccess(true)),
		).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, baseHash, markAppliedHash)

		bunDBOptHash, err := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
		).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, baseHash, bunDBOptHash)

		nopMigrationHash, err := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		).Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, baseHash, nopMigrationHash)
	})

	t.Run("multiple option calls compose by appending", func(t *testing.T) {
		t.Parallel()
		singleCall := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(
				migrate.WithTableName("custom_migrations"),
				migrate.WithLocksTableName("custom_locks"),
				migrate.WithMarkAppliedOnSuccess(true),
			),
			bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		)
		multipleCalls := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(migrate.WithTableName("custom_migrations")),
			bunmigrator.WithMigratorOpts(migrate.WithLocksTableName("custom_locks")),
			bunmigrator.WithMigratorOpts(migrate.WithMarkAppliedOnSuccess(true)),
			bunmigrator.WithBunDBOpts(),
			bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
			bunmigrator.WithMigrationOpts(),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		)
		onlyLocks := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigratorOpts(migrate.WithLocksTableName("custom_locks")),
			bunmigrator.WithMigratorOpts(migrate.WithMarkAppliedOnSuccess(true)),
			bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		)

		assert.Equal(t, 3, len(multipleCalls.MigratorOpts))
		assert.Equal(t, 1, len(multipleCalls.BunDBOpts))
		assert.Equal(t, 1, len(multipleCalls.MigrationOpts))

		hSingle, err := singleCall.Hash()
		assert.Nil(t, err)
		hMultiple, err := multipleCalls.Hash()
		assert.Nil(t, err)
		hOnlyLocks, err := onlyLocks.Hash()
		assert.Nil(t, err)

		assert.Equal(t, hSingle, hMultiple)
		assert.NotEqual(t, hMultiple, hOnlyLocks)
	})
}

func TestMigrateFromRootedAboveEmbeddedFSWithOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	bm := bunmigrator.New(
		"migrations",
		bunmigrator.WithFS(rootedAboveFS),
		bunmigrator.WithBunDBOpts(bun.WithDiscardUnknownColumns()),
		bunmigrator.WithMigratorOpts(migrate.WithTableName("custom_bun_migrations")),
		bunmigrator.WithMigratorOpts(migrate.WithLocksTableName("custom_bun_locks")),
		bunmigrator.WithMigratorOpts(migrate.WithMarkAppliedOnSuccess(true)),
	)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pg",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, bm)
	assert.NotEqual(t, nil, db)

	var numMigrationsRan int
	err := db.QueryRowContext(ctx, "select count(*) from custom_bun_migrations").Scan(&numMigrationsRan)
	assert.Nil(t, err)
	check.Equal(t, 2, numMigrationsRan)

	var locksTable sql.NullString
	err = db.QueryRowContext(ctx, "select to_regclass('public.custom_bun_locks')").Scan(&locksTable)
	assert.Nil(t, err)
	check.True(t, locksTable.Valid)

	var defaultTable sql.NullString
	err = db.QueryRowContext(ctx, "select to_regclass('public.bun_migrations')").Scan(&defaultTable)
	assert.Nil(t, err)
	check.False(t, defaultTable.Valid)

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)
}

func TestMigrateSubScopesFSAndMigrationOpts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("fs.Sub isolates MigrationsDir from sibling directories", func(t *testing.T) {
		t.Parallel()
		multiDirFS := fstest.MapFS{
			"migrations/20240604134100_init.up.sql": &fstest.MapFile{
				Data: []byte("CREATE TABLE scoped_items (id INT PRIMARY KEY);"),
			},
			"other/20240604134199_bad.up.sql": &fstest.MapFile{
				Data: []byte("THIS IS NOT VALID SQL AND MUST NOT RUN;"),
			},
		}
		bm := bunmigrator.New("migrations", bunmigrator.WithFS(multiDirFS))
		db := pgtestdb.New(t, pgtestdb.Config{
			DriverName: "pg",
			Host:       "localhost",
			User:       "postgres",
			Password:   "password",
			Port:       "5433",
			Options:    "sslmode=disable",
		}, bm)
		assert.NotEqual(t, nil, db)

		var numItems int
		err := db.QueryRowContext(ctx, "select count(*) from scoped_items").Scan(&numItems)
		assert.Nil(t, err)
		check.Equal(t, 0, numItems)
	})

	t.Run("WithMigrationOpts WithNopMigration records without executing SQL", func(t *testing.T) {
		t.Parallel()
		bm := bunmigrator.New(
			"migrations",
			bunmigrator.WithFS(rootedAboveFS),
			bunmigrator.WithMigrationOpts(migrate.WithNopMigration()),
		)
		db := pgtestdb.New(t, pgtestdb.Config{
			DriverName: "pg",
			Host:       "localhost",
			User:       "postgres",
			Password:   "password",
			Port:       "5433",
			Options:    "sslmode=disable",
		}, bm)
		assert.NotEqual(t, nil, db)

		var numMigrationsRan int
		err := db.QueryRowContext(ctx, "select count(*) from bun_migrations").Scan(&numMigrationsRan)
		assert.Nil(t, err)
		check.Equal(t, 2, numMigrationsRan)

		var usersTable sql.NullString
		err = db.QueryRowContext(ctx, "select to_regclass('public.users')").Scan(&usersTable)
		assert.Nil(t, err)
		check.False(t, usersTable.Valid)
	})
}
