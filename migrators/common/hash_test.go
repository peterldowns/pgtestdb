package common_test

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/peterldowns/testy/assert"

	"github.com/peterldowns/pgtestdb/migrators/common"
)

func TestRecursiveHash(t *testing.T) {
	t.Parallel()
	hash1 := common.NewRecursiveHash()
	hash2 := common.NewRecursiveHash()
	assert.Equal(t, hash1.String(), hash2.String())
}

func TestRecursivityOfAdd(t *testing.T) {
	t.Parallel()
	hash1 := common.NewRecursiveHash()
	hash1.Add([]byte("helloworld"))
	hash2 := common.NewRecursiveHash()
	hash2.Add([]byte("hello"))
	hash2.Add([]byte("world"))
	assert.NotEqual(t, hash1.String(), hash2.String())
}

func TestRecursivityOfFields(t *testing.T) {
	t.Parallel()
	hash1 := common.NewRecursiveHash(
		common.Field("hello", "world"),
	)
	hash2 := common.NewRecursiveHash(
		common.Field("hell", "o"),
		common.Field("worl", "d"),
	)
	assert.NotEqual(t, hash1.String(), hash2.String())
}

func TestRecursiveHashAddFieldAndAddFields(t *testing.T) {
	t.Parallel()

	t.Run("equivalent construction", func(t *testing.T) {
		t.Parallel()
		h1 := common.NewRecursiveHash(
			common.Field("table", "migrations"),
			common.Field("enabled", true),
			common.Field("version", 3),
		)
		h2 := common.NewRecursiveHash()
		h2.AddFields(
			common.Field("table", "migrations"),
			common.Field("enabled", true),
			common.Field("version", 3),
		)
		h3 := common.NewRecursiveHash()
		h3.AddField("table", "migrations")
		h3.AddField("enabled", true)
		h3.AddField("version", 3)

		assert.Equal(t, h1.String(), h2.String())
		assert.Equal(t, h1.String(), h3.String())
	})

	t.Run("sensitive to key value and order", func(t *testing.T) {
		t.Parallel()
		base := common.NewRecursiveHash(
			common.Field("a", "1"),
			common.Field("b", "2"),
		)
		diffVal := common.NewRecursiveHash(
			common.Field("a", "1"),
			common.Field("b", "3"),
		)
		diffKey := common.NewRecursiveHash(
			common.Field("a", "1"),
			common.Field("c", "2"),
		)
		diffOrder := common.NewRecursiveHash(
			common.Field("b", "2"),
			common.Field("a", "1"),
		)

		assert.NotEqual(t, base.String(), diffVal.String())
		assert.NotEqual(t, base.String(), diffKey.String())
		assert.NotEqual(t, base.String(), diffOrder.String())
	})
}

func TestHashFileAndHashFiles(t *testing.T) {
	t.Parallel()

	t.Run("disk files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		f1 := filepath.Join(dir, "0001_init.sql")
		f2 := filepath.Join(dir, "0002_users.sql")
		assert.Nil(t, os.WriteFile(f1, []byte("CREATE TABLE a (id INT);"), 0o600))
		assert.Nil(t, os.WriteFile(f2, []byte("CREATE TABLE b (id INT);"), 0o600))

		hFile1, err := common.HashFile(f1)
		assert.Nil(t, err)
		assert.NotEqual(t, "", hFile1)

		hFile1Again, err := common.HashFile(f1)
		assert.Nil(t, err)
		assert.Equal(t, hFile1, hFile1Again)

		hFilesSingle, err := common.HashFiles(nil, f1)
		assert.Nil(t, err)
		assert.Equal(t, hFile1, hFilesSingle)

		hBoth, err := common.HashFiles(nil, f1, f2)
		assert.Nil(t, err)
		assert.NotEqual(t, hFile1, hBoth)

		hReversed, err := common.HashFiles(nil, f2, f1)
		assert.Nil(t, err)
		assert.NotEqual(t, hBoth, hReversed)

		assert.Nil(t, os.WriteFile(f1, []byte("CREATE TABLE a (id BIGINT);"), 0o600))
		hFile1Modified, err := common.HashFile(f1)
		assert.Nil(t, err)
		assert.NotEqual(t, hFile1, hFile1Modified)
	})

	t.Run("virtual fs matches disk", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		f1 := filepath.Join(dir, "0001_init.sql")
		f2 := filepath.Join(dir, "0002_users.sql")
		c1 := []byte("CREATE TABLE a (id INT);")
		c2 := []byte("CREATE TABLE b (id INT);")
		assert.Nil(t, os.WriteFile(f1, c1, 0o600))
		assert.Nil(t, os.WriteFile(f2, c2, 0o600))

		fsys := fstest.MapFS{
			"migrations/0001_init.sql":  &fstest.MapFile{Data: c1},
			"migrations/0002_users.sql": &fstest.MapFile{Data: c2},
		}

		diskHash, err := common.HashFiles(nil, f1, f2)
		assert.Nil(t, err)
		fsHash, err := common.HashFiles(fsys, "migrations/0001_init.sql", "migrations/0002_users.sql")
		assert.Nil(t, err)
		assert.Equal(t, diskHash, fsHash)
	})

	t.Run("error paths", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		missing := filepath.Join(dir, "does_not_exist.sql")

		_, err := common.HashFile(missing)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, os.ErrNotExist))

		_, err = common.HashFiles(nil, missing)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, os.ErrNotExist))

		// Passing a directory path to HashFile fails when reading.
		_, err = common.HashFile(dir)
		assert.Error(t, err)

		fsys := fstest.MapFS{
			"a.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
		}
		_, err = common.HashFiles(fsys, "a.sql", "missing.sql")
		assert.Error(t, err)
		assert.True(t, errors.Is(err, os.ErrNotExist))
	})
}

func TestHashDirAndHashDirs(t *testing.T) {
	t.Parallel()

	t.Run("disk directories and patterns", func(t *testing.T) {
		t.Parallel()
		dir1 := t.TempDir()
		dir2 := t.TempDir()

		sql1 := filepath.Join(dir1, "0001_init.sql")
		txt1 := filepath.Join(dir1, "README.txt")
		sql2 := filepath.Join(dir2, "0002_more.sql")
		assert.Nil(t, os.WriteFile(sql1, []byte("CREATE TABLE a (id INT);"), 0o600))
		assert.Nil(t, os.WriteFile(txt1, []byte("ignore me"), 0o600))
		assert.Nil(t, os.WriteFile(sql2, []byte("CREATE TABLE b (id INT);"), 0o600))

		hDir1, err := common.HashDir(dir1)
		assert.Nil(t, err)
		hDirs1, err := common.HashDirs(nil, "*.sql", dir1)
		assert.Nil(t, err)
		assert.Equal(t, hDir1, hDirs1)

		// Changing a non-matching file does not change HashDir.
		assert.Nil(t, os.WriteFile(txt1, []byte("changed non-sql"), 0o600))
		hDir1AfterTxt, err := common.HashDir(dir1)
		assert.Nil(t, err)
		assert.Equal(t, hDir1, hDir1AfterTxt)

		// Changing the pattern to match *.txt produces a different hash.
		hTxt, err := common.HashDirs(nil, "*.txt", dir1)
		assert.Nil(t, err)
		assert.NotEqual(t, hDir1, hTxt)

		// Hashing multiple directories incorporates both.
		hBoth, err := common.HashDirs(nil, "*.sql", dir1, dir2)
		assert.Nil(t, err)
		assert.NotEqual(t, hDir1, hBoth)

		// Modifying a matching SQL file changes the hash.
		assert.Nil(t, os.WriteFile(sql1, []byte("CREATE TABLE a (id BIGINT);"), 0o600))
		hDir1Modified, err := common.HashDir(dir1)
		assert.Nil(t, err)
		assert.NotEqual(t, hDir1, hDir1Modified)

		// Adding a new matching SQL file changes the hash.
		assert.Nil(t, os.WriteFile(filepath.Join(dir1, "0003_extra.sql"), []byte("SELECT 1;"), 0o600))
		hDir1Added, err := common.HashDir(dir1)
		assert.Nil(t, err)
		assert.NotEqual(t, hDir1Modified, hDir1Added)
	})

	t.Run("virtual fs matches disk", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		c1 := []byte("CREATE TABLE a (id INT);")
		c2 := []byte("CREATE TABLE b (id INT);")
		assert.Nil(t, os.WriteFile(filepath.Join(dir, "0001.sql"), c1, 0o600))
		assert.Nil(t, os.WriteFile(filepath.Join(dir, "0002.sql"), c2, 0o600))

		fsys := fstest.MapFS{
			"migrations/0001.sql": &fstest.MapFile{Data: c1},
			"migrations/0002.sql": &fstest.MapFile{Data: c2},
			"other/9999.sql":      &fstest.MapFile{Data: []byte("SELECT 9999;")},
		}

		diskHash, err := common.HashDir(dir)
		assert.Nil(t, err)
		fsHash, err := common.HashDirs(fsys, "*.sql", "migrations")
		assert.Nil(t, err)
		assert.Equal(t, diskHash, fsHash)

		fsBoth, err := common.HashDirs(fsys, "*.sql", "migrations", "other")
		assert.Nil(t, err)
		assert.NotEqual(t, fsHash, fsBoth)

		rootFS := fstest.MapFS{
			"0001.sql": &fstest.MapFile{Data: c1},
			"0002.sql": &fstest.MapFile{Data: c2},
		}
		rootHash, err := common.HashDirs(rootFS, "*.sql", ".")
		assert.Nil(t, err)
		assert.Equal(t, diskHash, rootHash)
	})

	t.Run("empty and nonexistent dirs and error paths", func(t *testing.T) {
		t.Parallel()
		emptyDir := t.TempDir()
		emptyHash, err := common.HashDir(emptyDir)
		assert.Nil(t, err)
		assert.Equal(t, common.NewRecursiveHash().String(), emptyHash)

		// Non-existent disk directory yields empty glob result (os.DirFS + fs.Glob ignores ErrNotExist).
		missingDir := filepath.Join(emptyDir, "does_not_exist")
		missingHash, err := common.HashDir(missingDir)
		assert.Nil(t, err)
		assert.Equal(t, emptyHash, missingHash)

		// Invalid glob pattern returns path.ErrBadPattern on disk and virtual FS.
		_, err = common.HashDirs(nil, "[", emptyDir)
		assert.Error(t, err)
		assert.True(t, errors.Is(err, path.ErrBadPattern))

		fsys := fstest.MapFS{
			"migrations/0001.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
		}
		_, err = common.HashDirs(fsys, "[", "migrations")
		assert.Error(t, err)
		assert.True(t, errors.Is(err, path.ErrBadPattern))

		// Invalid fs.Sub paths return an error.
		_, err = common.HashDirs(fsys, "*.sql", "")
		assert.Error(t, err)
		_, err = common.HashDirs(fsys, "*.sql", "../escape")
		assert.Error(t, err)
		_, err = common.HashDirs(fsys, "*.sql", "/absolute")
		assert.Error(t, err)
	})
}

func TestRecursiveHashAddFilesAndAddDirs(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"migrations/0001.sql": &fstest.MapFile{Data: []byte("CREATE TABLE a (id INT);")},
		"migrations/0002.sql": &fstest.MapFile{Data: []byte("CREATE TABLE b (id INT);")},
		"atlas.sum":           &fstest.MapFile{Data: []byte("h1:abc123")},
	}

	h1 := common.NewRecursiveHash(common.Field("table", "migrations"))
	assert.Nil(t, h1.AddDirs(fsys, "*.sql", "migrations"))
	assert.Nil(t, h1.AddFiles(fsys, "atlas.sum"))

	h2 := common.NewRecursiveHash(common.Field("table", "migrations"))
	assert.Nil(t, h2.AddDirs(fsys, "*.sql", "migrations"))
	assert.Nil(t, h2.AddFiles(fsys, "atlas.sum"))
	assert.Equal(t, h1.String(), h2.String())

	// Different field changes combined hash.
	hDiffField := common.NewRecursiveHash(common.Field("table", "other_table"))
	assert.Nil(t, hDiffField.AddDirs(fsys, "*.sql", "migrations"))
	assert.Nil(t, hDiffField.AddFiles(fsys, "atlas.sum"))
	assert.NotEqual(t, h1.String(), hDiffField.String())

	// Omitting AddFiles changes combined hash.
	hNoSum := common.NewRecursiveHash(common.Field("table", "migrations"))
	assert.Nil(t, hNoSum.AddDirs(fsys, "*.sql", "migrations"))
	assert.NotEqual(t, h1.String(), hNoSum.String())

	// Error paths do not succeed and propagate underlying errors.
	hErr := common.NewRecursiveHash()
	err := hErr.AddFiles(fsys, "missing.sql")
	assert.Error(t, err)
	assert.True(t, errors.Is(err, os.ErrNotExist))
	assert.Equal(t, common.NewRecursiveHash().String(), hErr.String())

	err = hErr.AddDirs(fsys, "[", "migrations")
	assert.Error(t, err)
	assert.True(t, errors.Is(err, path.ErrBadPattern))

	err = hErr.AddDirs(fsys, "*.sql", "../invalid")
	assert.Error(t, err)
}
