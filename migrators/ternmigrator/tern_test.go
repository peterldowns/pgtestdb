package ternmigrator_test

import (
	"context"
	"embed"
	"fmt"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/ternmigrator"
)

func TestTernMigratorFromDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := ternmigrator.New("migrations")
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)

	assert.NoFailures(t, func() {
		var numMigrationsRan int
		query := fmt.Sprintf("SELECT MAX(version) FROM %s;", m.TableName)
		assert.Nil(t, db.QueryRowContext(ctx, query).Scan(&numMigrationsRan))
		check.Equal(t, 2, numMigrationsRan)
	})

	var numUsers int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

//go:embed migrations/*.sql
var exampleFS embed.FS

func TestTernMigratorFromFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := ternmigrator.New("migrations", ternmigrator.WithFS(exampleFS))
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)

	assert.NoFailures(t, func() {
		var numMigrationsRan int
		query := fmt.Sprintf("SELECT MAX(version) FROM %s;", m.TableName)
		assert.Nil(t, db.QueryRowContext(ctx, query).Scan(&numMigrationsRan))
		check.Equal(t, 2, numMigrationsRan)
	})

	var numUsers int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

func TestTernMigratorWithTableName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := ternmigrator.New("migrations", ternmigrator.WithTableName("some_other_table"))
	db := pgtestdb.New(t, pgtestdb.Config{
		DriverName: "pgx",
		Host:       "localhost",
		User:       "postgres",
		Password:   "password",
		Port:       "5433",
		Options:    "sslmode=disable",
	}, m)

	assert.NoFailures(t, func() {
		var numMigrationsRan int
		query := fmt.Sprintf("SELECT MAX(version) FROM %s;", m.TableName)
		assert.Nil(t, db.QueryRowContext(ctx, query).Scan(&numMigrationsRan))
		check.Equal(t, 2, numMigrationsRan)
	})

	var numUsers int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&numUsers)
	assert.Nil(t, err)
	check.Equal(t, 0, numUsers)

	var numCats int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cats").Scan(&numCats)
	assert.Nil(t, err)
	check.Equal(t, 0, numCats)

	var numBlogPosts int
	err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM blog_posts").Scan(&numBlogPosts)
	assert.Nil(t, err)
	check.Equal(t, 0, numBlogPosts)
}

func TestTernMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("deterministic and disk matches embedded FS", func(t *testing.T) {
		t.Parallel()
		fromDisk := ternmigrator.New("migrations")
		fromFS := ternmigrator.New("migrations", ternmigrator.WithFS(exampleFS))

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
		mDefault := ternmigrator.New("migrations", ternmigrator.WithFS(exampleFS))
		mExplicitDefault := ternmigrator.New(
			"migrations",
			ternmigrator.WithFS(exampleFS),
			ternmigrator.WithTableName(ternmigrator.DefaultTableName),
		)
		mCustom := ternmigrator.New(
			"migrations",
			ternmigrator.WithFS(exampleFS),
			ternmigrator.WithTableName("custom.schema_version"),
		)

		hDefault, err := mDefault.Hash()
		assert.Nil(t, err)
		hExplicitDefault, err := mExplicitDefault.Hash()
		assert.Nil(t, err)
		hCustom, err := mCustom.Hash()
		assert.Nil(t, err)

		check.Equal(t, hDefault, hExplicitDefault)
		check.NotEqual(t, hDefault, hCustom)
	})

	t.Run("sensitive to migration files", func(t *testing.T) {
		t.Parallel()
		fs1 := fstest.MapFS{
			"migrations/001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1 (id INT);")},
		}
		fs2 := fstest.MapFS{
			"migrations/001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t2 (id INT);")},
		}
		fs3 := fstest.MapFS{
			"migrations/001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t1 (id INT);")},
			"migrations/002_more.sql": &fstest.MapFile{Data: []byte("CREATE TABLE t3 (id INT);")},
		}

		h1, err := ternmigrator.New("migrations", ternmigrator.WithFS(fs1)).Hash()
		assert.Nil(t, err)
		h2, err := ternmigrator.New("migrations", ternmigrator.WithFS(fs2)).Hash()
		assert.Nil(t, err)
		h3, err := ternmigrator.New("migrations", ternmigrator.WithFS(fs3)).Hash()
		assert.Nil(t, err)

		check.NotEqual(t, h1, h2)
		check.NotEqual(t, h1, h3)
		check.NotEqual(t, h2, h3)
	})

	t.Run("returns error for invalid FS path", func(t *testing.T) {
		t.Parallel()
		m := ternmigrator.New("../invalid", ternmigrator.WithFS(exampleFS))
		_, err := m.Hash()
		assert.Error(t, err)
	})
}
