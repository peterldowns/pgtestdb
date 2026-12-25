package atlasmigrator_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/atlasmigrator"
)

func TestDirMigrator(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := atlasmigrator.NewDirMigrator("migrations")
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
}

func TestDirMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism on repo migrations", func(t *testing.T) {
		t.Parallel()
		m := atlasmigrator.NewDirMigrator("migrations")
		h1, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, "", h1)

		h2, err := m.Hash()
		assert.Nil(t, err)
		assert.Equal(t, h1, h2)
	})

	t.Run("sensitive to sql and atlas.sum changes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sqlPath := filepath.Join(dir, "20230527172605_init.sql")
		sumPath := filepath.Join(dir, "atlas.sum")
		assert.Nil(t, os.WriteFile(sqlPath, []byte("CREATE TABLE users (id INT);"), 0o600))

		m := atlasmigrator.NewDirMigrator(dir)
		hNoSum, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, "", hNoSum)

		// Repeated Hash() calls without changes are deterministic.
		hNoSumAgain, err := m.Hash()
		assert.Nil(t, err)
		assert.Equal(t, hNoSum, hNoSumAgain)

		// Adding a non-SQL, non-atlas.sum file does not affect the hash.
		assert.Nil(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("notes"), 0o600))
		hWithReadme, err := m.Hash()
		assert.Nil(t, err)
		assert.Equal(t, hNoSum, hWithReadme)

		// Adding atlas.sum changes the hash.
		assert.Nil(t, os.WriteFile(sumPath, []byte("h1:initialsum\n"), 0o600))
		hWithSum, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, hNoSum, hWithSum)

		// Modifying atlas.sum changes the hash.
		assert.Nil(t, os.WriteFile(sumPath, []byte("h1:updatedsum\n"), 0o600))
		hModifiedSum, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, hWithSum, hModifiedSum)

		// Modifying SQL file changes the hash.
		assert.Nil(t, os.WriteFile(sqlPath, []byte("CREATE TABLE users (id BIGINT);"), 0o600))
		hModifiedSQL, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, hModifiedSum, hModifiedSQL)
	})

	t.Run("non-NotExist error on atlas.sum is returned", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		assert.Nil(t, os.WriteFile(filepath.Join(dir, "0001.sql"), []byte("SELECT 1;"), 0o600))
		// Make atlas.sum a directory so reading it fails with EISDIR (not os.ErrNotExist).
		assert.Nil(t, os.Mkdir(filepath.Join(dir, "atlas.sum"), 0o700))

		m := atlasmigrator.NewDirMigrator(dir)
		_, err := m.Hash()
		assert.Error(t, err)
	})
}
