package goosemigrator_test

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/goosemigrator"
)

func TestGooseMigratorFromDiskWithSubdirectory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := goosemigrator.New("./migrations")
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration int
		err := db.QueryRowContext(ctx, "select max(version_id) from goose_db_version").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, 2, lastAppliedMigration)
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

func TestGooseMigratorFromDiskWithParentDirectoryRelativePath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := goosemigrator.New("../../migrators/goosemigrator/migrations")
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration int
		err := db.QueryRowContext(ctx, "select max(version_id) from goose_db_version").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, 2, lastAppliedMigration)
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

func TestGooseMigratorFromEmbedFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	gm := goosemigrator.New(
		"migrations",
		goosemigrator.WithFS(exampleFS),
		goosemigrator.WithTableName("goose_example_migrations"),
	)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, gm)
	assert.NotEqual(t, nil, db)

	assert.NoFailures(t, func() {
		var lastAppliedMigration int
		err := db.QueryRowContext(ctx, "select max(version_id) from goose_example_migrations").Scan(&lastAppliedMigration)
		assert.Nil(t, err)
		check.Equal(t, 2, lastAppliedMigration)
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

func TestGooseMigratorFromDiskWithAbsolutePath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	absPath, err := filepath.Abs("migrations")
	assert.Nil(t, err)

	m := goosemigrator.New(absPath)
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

	var lastAppliedMigration int
	err = db.QueryRowContext(ctx, "select max(version_id) from goose_db_version").Scan(&lastAppliedMigration)
	assert.Nil(t, err)
	check.Equal(t, 2, lastAppliedMigration)
}

func TestGooseMigratorWithNilFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := goosemigrator.New("./migrations", goosemigrator.WithFS(nil))
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)
	assert.NotEqual(t, nil, db)

	var lastAppliedMigration int
	err := db.QueryRowContext(ctx, "select max(version_id) from goose_db_version").Scan(&lastAppliedMigration)
	assert.Nil(t, err)
	check.Equal(t, 2, lastAppliedMigration)

	var numUsers int
	err = db.QueryRowContext(ctx, "select count(*) from users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)
}

func TestGooseMigratorWithFSNonLocalPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Non-local paths passed with WithFS must NOT be silently truncated to
	// filepath.Base; io/fs.Sub should reject them as invalid paths.
	for _, badPath := range []string{"../migrations", "/migrations", "/foo/migrations"} {
		m := goosemigrator.New(badPath, goosemigrator.WithFS(exampleFS))
		check.Equal(t, badPath, m.MigrationsDir)

		_, hashErr := m.Hash()
		var hashPathErr *fs.PathError
		assert.True(t, errors.As(hashErr, &hashPathErr))
		check.Equal(t, badPath, hashPathErr.Path)

		migrateErr := m.Migrate(ctx, nil, pgtestdb.Config{})
		var migratePathErr *fs.PathError
		assert.True(t, errors.As(migrateErr, &migratePathErr))
		check.Equal(t, badPath, migratePathErr.Path)
	}

	// Relative local path with leading "./" is cleaned with path.Clean for io/fs.
	mClean := goosemigrator.New("./migrations", goosemigrator.WithFS(exampleFS))
	check.Equal(t, "migrations", mClean.MigrationsDir)
	hClean, err := mClean.Hash()
	assert.Nil(t, err)
	hPlain, err := goosemigrator.New("migrations", goosemigrator.WithFS(exampleFS)).Hash()
	assert.Nil(t, err)
	check.Equal(t, hPlain, hClean)
}

func TestGooseMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism and path equivalence", func(t *testing.T) {
		t.Parallel()
		absPath, err := filepath.Abs("migrations")
		assert.Nil(t, err)

		mRel := goosemigrator.New("./migrations")
		mParent := goosemigrator.New("../../migrators/goosemigrator/migrations")
		mAbs := goosemigrator.New(absPath)
		mNilFS := goosemigrator.New("./migrations", goosemigrator.WithFS(nil))
		mEmbed := goosemigrator.New("migrations", goosemigrator.WithFS(exampleFS))

		hRel1, err := mRel.Hash()
		assert.Nil(t, err)
		hRel2, err := mRel.Hash()
		assert.Nil(t, err)
		hParent, err := mParent.Hash()
		assert.Nil(t, err)
		hAbs, err := mAbs.Hash()
		assert.Nil(t, err)
		hNilFS, err := mNilFS.Hash()
		assert.Nil(t, err)
		hEmbed, err := mEmbed.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, "", hRel1)
		check.Equal(t, hRel1, hRel2)
		check.Equal(t, hRel1, hParent)
		check.Equal(t, hRel1, hAbs)
		check.Equal(t, hRel1, hNilFS)
		check.Equal(t, hRel1, hEmbed)
	})

	t.Run("file changes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		migFile := filepath.Join(dir, "0001_init.sql")
		err := os.WriteFile(migFile, []byte("-- +goose Up\nCREATE TABLE a (id INT);\n"), 0o600)
		assert.Nil(t, err)

		m := goosemigrator.New(dir)
		h1, err := m.Hash()
		assert.Nil(t, err)

		err = os.WriteFile(migFile, []byte("-- +goose Up\nCREATE TABLE a (id BIGINT);\n"), 0o600)
		assert.Nil(t, err)

		h2, err := m.Hash()
		assert.Nil(t, err)
		check.NotEqual(t, h1, h2)
	})

	t.Run("options", func(t *testing.T) {
		t.Parallel()
		mDefault := goosemigrator.New("migrations", goosemigrator.WithFS(exampleFS))
		mCustomTable := goosemigrator.New(
			"migrations",
			goosemigrator.WithFS(exampleFS),
			goosemigrator.WithTableName("custom_goose_version"),
		)
		mMapFS := goosemigrator.New(
			"migrations",
			goosemigrator.WithFS(fstest.MapFS{
				"migrations/0001_other.sql": {Data: []byte("-- +goose Up\nSELECT 1;\n")},
			}),
		)

		hDefault, err := mDefault.Hash()
		assert.Nil(t, err)
		hCustomTable, err := mCustomTable.Hash()
		assert.Nil(t, err)
		hMapFS, err := mMapFS.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, hDefault, hCustomTable)
		check.NotEqual(t, hDefault, hMapFS)
	})
}
