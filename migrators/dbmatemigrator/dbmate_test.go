package dbmatemigrator_test

import (
	"context"
	"embed"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/dbmatemigrator"
)

func TestDbmateMigratorWithOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := dbmatemigrator.New(
		dbmatemigrator.WithDir("migrations", "more"),
		dbmatemigrator.WithTableName("dbmate_migrations_example"),
	)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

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

	var numMigrations int
	err = db.QueryRowContext(ctx, "select count(*) from dbmate_migrations_example").Scan(&numMigrations)
	assert.Nil(t, err)
	check.Equal(t, 3, numMigrations)

	var defaultTableExists bool
	err = db.QueryRowContext(
		ctx,
		"select exists(select 1 from information_schema.tables where table_schema = 'public' and table_name = 'schema_migrations')",
	).Scan(&defaultTableExists)
	assert.Nil(t, err)
	check.False(t, defaultTableExists)

	var funcResult string
	err = db.QueryRowContext(ctx, "select testdb()").Scan(&funcResult)
	assert.Nil(t, err)
	check.Equal(t, "dummy", funcResult)
}

//go:embed migrations/*.sql more/*.sql
var migrationsFS embed.FS

func TestDbmateMigratorWithFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := dbmatemigrator.New(
		dbmatemigrator.WithDir("migrations", "more"),
		dbmatemigrator.WithFS(migrationsFS),
	)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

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

	var numMigrations int
	err = db.QueryRowContext(ctx, "select count(*) from schema_migrations").Scan(&numMigrations)
	assert.Nil(t, err)
	check.Equal(t, 3, numMigrations)

	var funcResult string
	err = db.QueryRowContext(ctx, "select testdb()").Scan(&funcResult)
	assert.Nil(t, err)
	check.Equal(t, "dummy", funcResult)
}

func TestDbmateMigratorWithDefaults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// If you're using the default settings, you don't need to pass any options.
	// This will read migrations from disk, from the folder "./db/migrations",
	// and store the results in the "schema_migrations" table.
	m := dbmatemigrator.New()
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

	var numMigrations int
	err := db.QueryRowContext(ctx, "select count(*) from schema_migrations").Scan(&numMigrations)
	assert.Nil(t, err)
	check.Equal(t, 1, numMigrations)

	var version string
	err = db.QueryRowContext(ctx, "select version from schema_migrations").Scan(&version)
	assert.Nil(t, err)
	check.Equal(t, "20230527221807", version)
}

//nolint:paralleltest // changes process working directory via os.Chdir to isolate db/schema.sql output
func TestDbmateMigratorWithAutoDumpSchemaFalse(t *testing.T) {
	ctx := context.Background()

	origDir, err := os.Getwd()
	assert.Nil(t, err)
	tmpDir := t.TempDir()
	err = os.Chdir(tmpDir)
	assert.Nil(t, err)
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
	})

	m := dbmatemigrator.New(
		dbmatemigrator.WithDir("migrations", "more"),
		dbmatemigrator.WithFS(migrationsFS),
		dbmatemigrator.WithTableName("dbmate_no_dump_migrations"),
		dbmatemigrator.WithAutoDumpSchema(false),
	)
	check.False(t, m.AutoDumpSchema)

	// Provision a fresh empty database via NoopMigrator so m.Migrate always
	// executes even if a cached template database already exists.
	testCfg := pgtestdb.Custom(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, pgtestdb.NoopMigrator{})

	err = m.Migrate(ctx, nil, *testCfg)
	assert.Nil(t, err)

	schemaPath := filepath.Join(tmpDir, "db", "schema.sql")
	_, statErr := os.Stat(schemaPath)
	check.True(t, errors.Is(statErr, os.ErrNotExist))

	db, err := testCfg.Connect()
	assert.Nil(t, err)
	t.Cleanup(func() {
		_ = db.Close()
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

	var numMigrations int
	err = db.QueryRowContext(ctx, "select count(*) from dbmate_no_dump_migrations").Scan(&numMigrations)
	assert.Nil(t, err)
	check.Equal(t, 3, numMigrations)
}

func TestDbmateMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism", func(t *testing.T) {
		t.Parallel()
		m1 := dbmatemigrator.New(dbmatemigrator.WithDir("migrations", "more"))
		m2 := dbmatemigrator.New(dbmatemigrator.WithDir("migrations", "more"))

		h1, err := m1.Hash()
		assert.Nil(t, err)
		h2, err := m1.Hash()
		assert.Nil(t, err)
		h3, err := m2.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, "", h1)
		check.Equal(t, h1, h2)
		check.Equal(t, h1, h3)
	})

	t.Run("file changes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		migFile := filepath.Join(dir, "0001_init.sql")
		err := os.WriteFile(migFile, []byte("-- migrate:up\nCREATE TABLE a (id INT);\n-- migrate:down\nDROP TABLE a;\n"), 0o600)
		assert.Nil(t, err)

		m := dbmatemigrator.New(dbmatemigrator.WithDir(dir))
		h1, err := m.Hash()
		assert.Nil(t, err)

		err = os.WriteFile(migFile, []byte("-- migrate:up\nCREATE TABLE a (id BIGINT);\n-- migrate:down\nDROP TABLE a;\n"), 0o600)
		assert.Nil(t, err)

		h2, err := m.Hash()
		assert.Nil(t, err)
		check.NotEqual(t, h1, h2)
	})

	t.Run("options", func(t *testing.T) {
		t.Parallel()
		mBase := dbmatemigrator.New(
			dbmatemigrator.WithDir("migrations"),
			dbmatemigrator.WithTableName("table_a"),
		)
		mDiffTable := dbmatemigrator.New(
			dbmatemigrator.WithDir("migrations"),
			dbmatemigrator.WithTableName("table_b"),
		)
		mDiffDir := dbmatemigrator.New(
			dbmatemigrator.WithDir("migrations", "more"),
			dbmatemigrator.WithTableName("table_a"),
		)
		mEmbed := dbmatemigrator.New(
			dbmatemigrator.WithDir("migrations"),
			dbmatemigrator.WithTableName("table_a"),
			dbmatemigrator.WithFS(migrationsFS),
		)
		mMapFS := dbmatemigrator.New(
			dbmatemigrator.WithDir("migrations"),
			dbmatemigrator.WithTableName("table_a"),
			dbmatemigrator.WithFS(fstest.MapFS{
				"migrations/0001_other.sql": {Data: []byte("-- migrate:up\nSELECT 1;\n")},
			}),
		)

		hBase, err := mBase.Hash()
		assert.Nil(t, err)
		hDiffTable, err := mDiffTable.Hash()
		assert.Nil(t, err)
		hDiffDir, err := mDiffDir.Hash()
		assert.Nil(t, err)
		hEmbed, err := mEmbed.Hash()
		assert.Nil(t, err)
		hMapFS, err := mMapFS.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, hBase, hDiffTable)
		check.NotEqual(t, hBase, hDiffDir)
		check.Equal(t, hBase, hEmbed)
		check.NotEqual(t, hBase, hMapFS)
	})
}
