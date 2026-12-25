package bunmigrator

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path"
	"reflect"
	"runtime"
	"sort"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/common"
)

var _ pgtestdb.Migrator = (*BunMigrator)(nil)

// Option provides a way to configure the BunMigrator struct and its behaviour.
//
// bun migration documentation: https://bun.uptrace.dev/guide/migrations.html
//
// See:
//   - [WithFS]
//   - [WithBunDBOpts]
//   - [WithMigratorOpts]
//   - [WithMigrationOpts]
type Option func(*BunMigrator)

// WithFS specifies a `fs.FS` from which to read the migration files.
//
// Default: `<nil>` (reads from the real filesystem)
func WithFS(dir fs.FS) Option {
	return func(bm *BunMigrator) {
		bm.FS = dir
	}
}

// WithBunDBOpts appends options to pass to the bun.DB struct.
func WithBunDBOpts(opts ...bun.DBOption) Option {
	return func(bm *BunMigrator) {
		bm.BunDBOpts = append(bm.BunDBOpts, opts...)
	}
}

// WithMigratorOpts appends options to pass to the migrate.Migrator.
func WithMigratorOpts(opts ...migrate.MigratorOption) Option {
	return func(bm *BunMigrator) {
		bm.MigratorOpts = append(bm.MigratorOpts, opts...)
	}
}

// WithMigrationOpts appends options to pass to the migrate.Migrator.Migrate() func.
func WithMigrationOpts(opts ...migrate.MigrationOption) Option {
	return func(bm *BunMigrator) {
		bm.MigrationOpts = append(bm.MigrationOpts, opts...)
	}
}

// New returns a [BunMigrator], which is a pgtestdb.Migrator that
// uses bun to perform migrations.
//
// `migrationsDir` is the path to the directory containing migration files.
//
// You can configure the behaviour of bun by passing Options:
//   - [WithFS] allows you to use an embedded filesystem.
//   - [WithBunDBOpts] allows you to pass options to the underlying bun.DB struct.
//   - [WithMigrationOpts] allows you to pass options to the Migrate() function.
//   - [WithMigratorOpts] allows you to pass options to the Migrator struct.
func New(migrationsDir string, opts ...Option) *BunMigrator {
	bm := &BunMigrator{
		MigrationsDir: migrationsDir,
		FS:            nil,
	}
	for _, opt := range opts {
		opt(bm)
	}
	return bm
}

// BunMigrator is a pgtestdb.Migrator that uses bun to perform migrations.
//
// Because Hash() requires calculating a unique hash based on the contents of
// the migrations, this implementation only supports reading migration files
// from disk or an embedded filesystem.
type BunMigrator struct {
	MigrationsDir string
	FS            fs.FS
	BunDBOpts     []bun.DBOption
	MigratorOpts  []migrate.MigratorOption
	MigrationOpts []migrate.MigrationOption
}

func (bm *BunMigrator) Hash() (string, error) {
	hash := common.NewRecursiveHash()
	dir := bm.MigrationsDir
	if bm.FS != nil {
		dir = path.Clean(dir)
	}
	if err := hash.AddDirs(bm.FS, "*.sql", dir); err != nil {
		return "", err
	}
	db := bun.NewDB(&sql.DB{}, pgdialect.New(), bm.BunDBOpts...)
	hashReflectValue(
		hash,
		"BunDB",
		reflect.ValueOf(db).Elem(),
		map[string]bool{
			"BunDB.DB":            true,
			"BunDB.dialect":       true,
			"BunDB.stats":         true,
			"BunDB.fmter.dialect": true,
		},
		map[uintptr]bool{},
	)
	m := migrate.NewMigrator(db, &migrate.Migrations{}, bm.MigratorOpts...)
	hashReflectValue(
		hash,
		"Migrator",
		reflect.ValueOf(m).Elem(),
		map[string]bool{
			"Migrator.db":         true,
			"Migrator.migrations": true,
			"Migrator.ms":         true,
		},
		map[uintptr]bool{},
	)
	hashMigrationOpts(hash, bm.MigrationOpts)
	return hash.String(), nil
}

// Migrate migrates the template database.
func (bm *BunMigrator) Migrate(ctx context.Context, sqldb *sql.DB, _ pgtestdb.Config) error {
	var fsys fs.FS
	if bm.FS == nil {
		fsys = os.DirFS(bm.MigrationsDir)
	} else {
		dir := path.Clean(bm.MigrationsDir)
		if bm.MigrationsDir != "" && dir != "." {
			subFS, err := fs.Sub(bm.FS, dir)
			if err != nil {
				return err
			}
			fsys = subFS
		} else {
			fsys = bm.FS
		}
	}
	migrations := migrate.NewMigrations()
	if err := migrations.Discover(fsys); err != nil {
		return err
	}
	db := bun.NewDB(sqldb, pgdialect.New(), bm.BunDBOpts...)
	m := migrate.NewMigrator(db, migrations, bm.MigratorOpts...)
	// Initialize the bun migrator, creating the tables that keep track of which
	// migrations have been applied.
	if err := m.Init(ctx); err != nil {
		return err
	}
	// Apply the migrations.
	if _, err := m.Migrate(ctx, bm.MigrationOpts...); err != nil {
		return err
	}
	return nil
}

func hashMigrationOpts(hash common.RecursiveHash, opts []migrate.MigrationOption) {
	// migrate.MigrationOption takes an unexported *migrationConfig; construct one
	// via reflect and apply all configured options so Hash() reflects them.
	optType := reflect.TypeOf((*migrate.MigrationOption)(nil)).Elem()
	cfgVal := reflect.New(optType.In(0).Elem())
	for _, opt := range opts {
		if opt != nil {
			reflect.ValueOf(opt).Call([]reflect.Value{cfgVal})
		}
	}
	hashReflectValue(hash, "MigrationConfig", cfgVal.Elem(), nil, map[uintptr]bool{})
}

func hashReflectValue(
	hash common.RecursiveHash,
	prefix string,
	v reflect.Value,
	skipPaths map[string]bool,
	visited map[uintptr]bool,
) {
	if !v.IsValid() {
		hash.AddField(prefix, "<invalid>")
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		hash.AddField(prefix, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		hash.AddField(prefix, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		hash.AddField(prefix, v.Uint())
	case reflect.Float32, reflect.Float64:
		hash.AddField(prefix, v.Float())
	case reflect.Complex64, reflect.Complex128:
		hash.AddField(prefix, v.Complex())
	case reflect.String:
		hash.AddField(prefix, v.String())
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			fieldPath := prefix + "." + t.Field(i).Name
			if skipPaths[fieldPath] {
				continue
			}
			hashReflectValue(hash, fieldPath, v.Field(i), skipPaths, visited)
		}
	case reflect.Slice, reflect.Array:
		hash.AddField(prefix+".len", v.Len())
		for i := 0; i < v.Len(); i++ {
			hashReflectValue(hash, fmt.Sprintf("%s[%d]", prefix, i), v.Index(i), skipPaths, visited)
		}
	case reflect.Pointer:
		if v.IsNil() {
			hash.AddField(prefix, "<nil>")
			return
		}
		ptr := v.Pointer()
		if visited[ptr] {
			hash.AddField(prefix, "<cycle>")
			return
		}
		visited[ptr] = true
		hashReflectValue(hash, prefix, v.Elem(), skipPaths, visited)
		delete(visited, ptr)
	case reflect.Interface:
		if v.IsNil() {
			hash.AddField(prefix, "<nil>")
			return
		}
		elem := v.Elem()
		hash.AddField(prefix+".type", elem.Type().String())
		hashReflectValue(hash, prefix, elem, skipPaths, visited)
	case reflect.Map:
		if v.IsNil() {
			hash.AddField(prefix, "<nil>")
			return
		}
		type mapEntry struct {
			key string
			val reflect.Value
		}
		entries := make([]mapEntry, 0, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			kh := common.NewRecursiveHash()
			hashReflectValue(kh, "k", iter.Key(), nil, map[uintptr]bool{})
			entries = append(entries, mapEntry{
				key: kh.String(),
				val: iter.Value(),
			})
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].key < entries[j].key
		})
		for _, entry := range entries {
			hashReflectValue(hash, prefix+"["+entry.key+"]", entry.val, skipPaths, visited)
		}
	case reflect.Func:
		if v.IsNil() {
			hash.AddField(prefix, "<nil>")
			return
		}
		if fn := runtime.FuncForPC(v.Pointer()); fn != nil {
			hash.AddField(prefix, fn.Name())
		} else {
			hash.AddField(prefix, v.Type().String())
		}
	default:
		hash.AddField(prefix, v.Type().String())
	}
}
