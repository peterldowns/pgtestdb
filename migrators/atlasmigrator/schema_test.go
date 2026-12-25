package atlasmigrator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/atlasmigrator"
)

func TestSchemaMigrator(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	m := atlasmigrator.NewSchemaMigrator("schema.hcl")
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

func TestSchemaMigratorHash(t *testing.T) {
	t.Parallel()

	t.Run("determinism on repo schema", func(t *testing.T) {
		t.Parallel()
		m := atlasmigrator.NewSchemaMigrator("schema.hcl")
		h1, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, "", h1)

		h2, err := m.Hash()
		assert.Nil(t, err)
		assert.Equal(t, h1, h2)
	})

	t.Run("sensitive to schema file changes", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		schemaPath := filepath.Join(dir, "schema.hcl")
		assert.Nil(t, os.WriteFile(schemaPath, []byte("table \"users\" {}"), 0o600))

		m := atlasmigrator.NewSchemaMigrator(schemaPath)
		h1, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, "", h1)

		h2, err := m.Hash()
		assert.Nil(t, err)
		assert.Equal(t, h1, h2)

		assert.Nil(t, os.WriteFile(schemaPath, []byte("table \"users\" {} table \"cats\" {}"), 0o600))
		h3, err := m.Hash()
		assert.Nil(t, err)
		assert.NotEqual(t, h1, h3)
	})

	t.Run("missing schema file returns error", func(t *testing.T) {
		t.Parallel()
		m := atlasmigrator.NewSchemaMigrator(filepath.Join(t.TempDir(), "missing.hcl"))
		_, err := m.Hash()
		assert.Error(t, err)
		assert.True(t, errors.Is(err, os.ErrNotExist))
	})
}
