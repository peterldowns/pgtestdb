package golangmigrator_test

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/golangmigrator"
)

//go:embed migrations/*.sql
var exampleFS embed.FS

func TestMigrateFromEmbeddedFS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gm := golangmigrator.New(
		"migrations",
		golangmigrator.WithFS(exampleFS),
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
		var version int
		err := db.QueryRowContext(ctx, "select version from schema_migrations").Scan(&version)
		assert.Nil(t, err)
		check.Equal(t, 2, version)

		var dirty bool
		err = db.QueryRowContext(ctx, "select dirty from schema_migrations").Scan(&dirty)
		assert.Nil(t, err)
		check.False(t, dirty)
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
	gm := golangmigrator.New("migrations")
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
		var version int
		err := db.QueryRowContext(ctx, "select version from schema_migrations").Scan(&version)
		assert.Nil(t, err)
		check.Equal(t, 2, version)

		var dirty bool
		err = db.QueryRowContext(ctx, "select dirty from schema_migrations").Scan(&dirty)
		assert.Nil(t, err)
		check.False(t, dirty)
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

func TestGolangMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism", func(t *testing.T) {
		t.Parallel()
		gm1 := golangmigrator.New("migrations")
		gm2 := golangmigrator.New("migrations")

		h1, err := gm1.Hash()
		assert.Nil(t, err)
		h2, err := gm1.Hash()
		assert.Nil(t, err)
		h3, err := gm2.Hash()
		assert.Nil(t, err)

		check.NotEqual(t, "", h1)
		check.Equal(t, h1, h2)
		check.Equal(t, h1, h3)
	})

	t.Run("file changes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		migFile := filepath.Join(dir, "0001_init.up.sql")
		err := os.WriteFile(migFile, []byte("CREATE TABLE a (id INT);"), 0o600)
		assert.Nil(t, err)

		gm := golangmigrator.New(dir)
		h1, err := gm.Hash()
		assert.Nil(t, err)

		err = os.WriteFile(migFile, []byte("CREATE TABLE a (id BIGINT);"), 0o600)
		assert.Nil(t, err)

		h2, err := gm.Hash()
		assert.Nil(t, err)
		check.NotEqual(t, h1, h2)
	})

	t.Run("WithFS", func(t *testing.T) {
		t.Parallel()
		gmDisk := golangmigrator.New("migrations")
		gmEmbed := golangmigrator.New("migrations", golangmigrator.WithFS(exampleFS))
		gmMapFS := golangmigrator.New("migrations", golangmigrator.WithFS(fstest.MapFS{
			"migrations/0001_other.up.sql": {Data: []byte("CREATE TABLE other (id INT);")},
		}))

		hDisk, err := gmDisk.Hash()
		assert.Nil(t, err)
		hEmbed, err := gmEmbed.Hash()
		assert.Nil(t, err)
		hMapFS, err := gmMapFS.Hash()
		assert.Nil(t, err)

		check.Equal(t, hDisk, hEmbed)
		check.NotEqual(t, hDisk, hMapFS)
	})
}
