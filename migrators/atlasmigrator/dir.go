package atlasmigrator

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/common"
)

var _ pgtestdb.Migrator = (*DirMigrator)(nil)

// NewDirMigrator returns a [DirMigrator], which is a pgtestdb.Migrator that
// uses the `atlas` CLI tool to perform migrations.
//
//	atlas migrate apply --url $DB --dir file://$migrationsDirPath
func NewDirMigrator(
	migrationsDirPath string,
) *DirMigrator {
	return &DirMigrator{
		MigrationsDirPath: migrationsDirPath,
	}
}

// DirMigrator is a pgtestdb.Migrator that uses the `atlas` CLI
// tool to perform migrations.
//
//	atlas migrate apply --url $DB --dir file://$migrationsDirPath
//
// DirMigrator requires that it runs in an environment where the `atlas` CLI is
// in the $PATH. It shells out to that program to perform its migrations,
// as recommended by the Atlas maintainers.
type DirMigrator struct {
	MigrationsDirPath string
}

// Hash returns the md5 hash of all SQL files in MigrationsDirPath, along with
// atlas.sum if present.
func (m *DirMigrator) Hash() (string, error) {
	hash := common.NewRecursiveHash()
	if err := hash.AddDirs(nil, "*.sql", m.MigrationsDirPath); err != nil {
		return "", err
	}
	atlasSumPath := filepath.Join(m.MigrationsDirPath, "atlas.sum")
	if err := hash.AddFiles(nil, atlasSumPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return hash.String(), nil
}

// Migrate shells out to the `atlas` CLI program to migrate the template
// database.
//
//	atlas migrate apply --url $DB --dir file://$migrationsDirPath
func (m *DirMigrator) Migrate(
	ctx context.Context,
	_ *sql.DB,
	templateConf pgtestdb.Config,
) error {
	_, err := common.Execute(ctx, nil,
		"atlas",
		"migrate",
		"apply",
		"--url",
		templateConf.URL(),
		"--dir",
		"file://"+m.MigrationsDirPath,
	)
	return err
}
