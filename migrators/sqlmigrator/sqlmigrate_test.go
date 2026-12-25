package sqlmigrator_test

import (
	"context"
	"embed"
	"net/http"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	migrate "github.com/rubenv/sql-migrate"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/sqlmigrator"
)

func TestSQLMigratorFromDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	sm := sqlmigrator.New(&migrate.FileMigrationSource{
		Dir: "migrations",
	}, nil)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, sm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from public.gorp_migrations order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats.sql", lastAppliedMigration)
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

//go:embed migrations/*.sql
var exampleFS embed.FS

func TestSQLMigratorFromFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	sm := sqlmigrator.New(
		&migrate.EmbedFileSystemMigrationSource{
			FileSystem: exampleFS,
			Root:       "migrations",
		},
		&migrate.MigrationSet{
			SchemaName: "altschema",
			TableName:  "alt_migrations_table_name",
		},
	)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, sm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration string
		err := db.QueryRowContext(ctx, "select id from altschema.alt_migrations_table_name order by applied_at desc limit 1").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, "0002_cats.sql", lastAppliedMigration)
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

func TestSQLMigratorWithTableDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	sm := sqlmigrator.New(
		&migrate.EmbedFileSystemMigrationSource{
			FileSystem: exampleFS,
			Root:       "migrations",
		},
		&migrate.MigrationSet{
			DisableCreateTable: true,
			SchemaName:         "public",
			TableName:          "broken",
		},
	)
	cfg := pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	db := pgtestdb.New(t, cfg, pgtestdb.NoopMigrator{})
	assert.NotEqual(t, nil, db)

	// With DisableCreateTable enabled, sql-migrate should not create the
	// migrations table, so Migrate fails when the table does not already exist.
	err := sm.Migrate(ctx, db, cfg)
	assert.Error(t, err)

	// Confirm the table was not created.
	var lastAppliedMigration string
	err = db.QueryRowContext(ctx, "select id from public.broken order by applied_at desc limit 1").Scan(&lastAppliedMigration)
	assert.Error(t, err)

	// Once the migrations table is pre-created, Migrate succeeds.
	_, err = db.ExecContext(ctx, "create table public.broken (id text primary key, applied_at timestamptz)")
	assert.Nil(t, err)

	err = sm.Migrate(ctx, db, cfg)
	assert.Nil(t, err)

	err = db.QueryRowContext(ctx, "select id from public.broken order by applied_at desc limit 1").Scan(&lastAppliedMigration)
	assert.Nil(t, err)
	check.Equal(t, "0002_cats.sql", lastAppliedMigration)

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

func TestSQLMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("deterministic and disk matches embedded FS", func(t *testing.T) {
		t.Parallel()
		fromDisk := sqlmigrator.New(&migrate.FileMigrationSource{
			Dir: "migrations",
		}, nil)
		fromFS := sqlmigrator.New(&migrate.EmbedFileSystemMigrationSource{
			FileSystem: exampleFS,
			Root:       "migrations",
		}, &migrate.MigrationSet{})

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

	t.Run("sensitive to MigrationSet fields", func(t *testing.T) {
		t.Parallel()
		source := &migrate.EmbedFileSystemMigrationSource{
			FileSystem: exampleFS,
			Root:       "migrations",
		}

		base, err := sqlmigrator.New(source, &migrate.MigrationSet{}).Hash()
		assert.Nil(t, err)

		diffTable, err := sqlmigrator.New(source, &migrate.MigrationSet{
			TableName: "custom_migrations",
		}).Hash()
		assert.Nil(t, err)

		diffSchema, err := sqlmigrator.New(source, &migrate.MigrationSet{
			SchemaName: "custom_schema",
		}).Hash()
		assert.Nil(t, err)

		diffDisableCreateTable, err := sqlmigrator.New(source, &migrate.MigrationSet{
			DisableCreateTable: true,
		}).Hash()
		assert.Nil(t, err)

		diffIgnoreUnknown, err := sqlmigrator.New(source, &migrate.MigrationSet{
			IgnoreUnknown: true,
		}).Hash()
		assert.Nil(t, err)

		check.NotEqual(t, base, diffTable)
		check.NotEqual(t, base, diffSchema)
		check.NotEqual(t, base, diffDisableCreateTable)
		check.NotEqual(t, base, diffIgnoreUnknown)
		check.NotEqual(t, diffDisableCreateTable, diffIgnoreUnknown)
	})

	t.Run("sensitive to migration files and FS source", func(t *testing.T) {
		t.Parallel()
		fs1 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{
				Data: []byte("-- +migrate Up\nCREATE TABLE t1 (id INT);\n"),
			},
		}
		fs2 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{
				Data: []byte("-- +migrate Up\nCREATE TABLE t2 (id INT);\n"),
			},
		}
		fs3 := fstest.MapFS{
			"0001_init.sql": &fstest.MapFile{
				Data: []byte("-- +migrate Up\nCREATE TABLE t1 (id INT);\n"),
			},
			"0002_more.sql": &fstest.MapFile{
				Data: []byte("-- +migrate Up\nCREATE TABLE t3 (id INT);\n"),
			},
		}

		h1, err := sqlmigrator.New(&migrate.HttpFileSystemMigrationSource{
			FileSystem: http.FS(fs1),
		}, nil).Hash()
		assert.Nil(t, err)

		h2, err := sqlmigrator.New(&migrate.HttpFileSystemMigrationSource{
			FileSystem: http.FS(fs2),
		}, nil).Hash()
		assert.Nil(t, err)

		h3, err := sqlmigrator.New(&migrate.HttpFileSystemMigrationSource{
			FileSystem: http.FS(fs3),
		}, nil).Hash()
		assert.Nil(t, err)

		check.NotEqual(t, h1, h2)
		check.NotEqual(t, h1, h3)
		check.NotEqual(t, h2, h3)
	})

	t.Run("returns error for missing directory", func(t *testing.T) {
		t.Parallel()
		sm := sqlmigrator.New(&migrate.FileMigrationSource{
			Dir: "does_not_exist",
		}, nil)
		_, err := sm.Hash()
		assert.Error(t, err)
	})
}
