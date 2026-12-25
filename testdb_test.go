package pgtestdb_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"

	pgx "github.com/jackc/pgx/v5"      // "pgx" driver
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" driver
	_ "github.com/lib/pq"              // "postgres"
	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/internal/randid"
	"github.com/peterldowns/pgtestdb/internal/sessionlock"
	"github.com/peterldowns/pgtestdb/migrators/common"
)

// You should wrap pgtestdb.New inside your own helper, like this,
// which sets up the db configuration (based on your own environment/configs)
// and passes an instance of the Migrator interface.
func New(t *testing.T) *sql.DB {
	t.Helper()
	dbconf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	m := defaultMigrator()
	return pgtestdb.New(t, dbconf, m)
}

func TestConfigURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		conf pgtestdb.Config
		want string
	}{
		{
			name: "standard with options",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "localhost",
				Port:     "5433",
				Database: "mydb",
				Options:  "sslmode=disable",
			},
			want: "postgres://postgres:password@localhost:5433/mydb?sslmode=disable",
		},
		{
			name: "empty options omits question mark",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "localhost",
				Port:     "5433",
				Database: "mydb",
			},
			want: "postgres://postgres:password@localhost:5433/mydb",
		},
		{
			name: "empty database and empty options",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "localhost",
				Port:     "5433",
			},
			want: "postgres://postgres:password@localhost:5433/",
		},
		{
			name: "special characters in user password and database",
			conf: pgtestdb.Config{
				User:     "user@domain:1",
				Password: "p@ss/word?a#b%20",
				Host:     "localhost",
				Port:     "5433",
				Database: "my/db?foo#bar baz",
				Options:  "sslmode=disable",
			},
			want: "postgres://user%40domain%3A1:p%40ss%2Fword%3Fa%23b%2520@localhost:5433/my%2Fdb%3Ffoo%23bar%20baz?sslmode=disable",
		},
		{
			name: "empty port omits colon",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "localhost",
				Database: "mydb",
			},
			want: "postgres://postgres:password@localhost/mydb",
		},
		{
			name: "empty password omits colon",
			conf: pgtestdb.Config{
				User:     "postgres",
				Host:     "localhost",
				Port:     "5433",
				Database: "mydb",
			},
			want: "postgres://postgres@localhost:5433/mydb",
		},
		{
			name: "unix socket via options with port and empty host",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Port:     "5432",
				Database: "postgres",
				Options:  "host=%2Frun%2Fpostgresql",
			},
			want: "postgres://postgres:password@:5432/postgres?host=%2Frun%2Fpostgresql",
		},
		{
			name: "unix socket via options with empty host and empty port",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Database: "postgres",
				Options:  "host=%2Frun%2Fpostgresql",
			},
			want: "postgres://postgres:password@/postgres?host=%2Frun%2Fpostgresql",
		},
		{
			name: "ipv6 host with port",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "::1",
				Port:     "5433",
				Database: "mydb",
			},
			want: "postgres://postgres:password@[::1]:5433/mydb",
		},
		{
			name: "ipv6 host without port",
			conf: pgtestdb.Config{
				User:     "postgres",
				Password: "password",
				Host:     "::1",
				Database: "mydb",
			},
			want: "postgres://postgres:password@[::1]/mydb",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.conf.URL()
			check.Equal(t, tc.want, got)
			parsed, err := url.Parse(got)
			assert.Nil(t, err)
			check.Equal(t, "postgres", parsed.Scheme)
			check.Equal(t, tc.conf.Options, parsed.RawQuery)
			if tc.conf.Database != "" {
				check.Equal(t, "/"+tc.conf.Database, parsed.Path)
			}
		})
	}
}

// Checks to make sure that the testdb is created successfully and that all
// migrations are applied.
func TestNew(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := New(t)

	rows, err := db.QueryContext(ctx, "SELECT name FROM cats ORDER BY name ASC")
	assert.Nil(t, err)
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		assert.Nil(t, rows.Scan(&name))
		names = append(names, name)
	}
	assert.Nil(t, rows.Err())
	check.Equal(t, []string{"daisy", "sunny"}, names)
}

func TestCustom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbconf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	m := defaultMigrator()
	config := pgtestdb.Custom(t, dbconf, m)
	check.NotEqual(t, dbconf, *config)

	conn, err := pgx.Connect(ctx, config.URL())
	assert.Nil(t, err)
	defer func() {
		err := conn.Close(ctx)
		assert.Nil(t, err)
	}()

	var message string
	err = conn.QueryRow(ctx, "select 'hello world'").Scan(&message)
	assert.Nil(t, err)
	check.Equal(t, "hello world", message)

	rows, err := conn.Query(ctx, "SELECT name FROM cats ORDER BY name ASC")
	assert.Nil(t, err)
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		assert.Nil(t, rows.Scan(&name))
		names = append(names, name)
	}
	assert.Nil(t, rows.Err())
	check.Equal(t, []string{"daisy", "sunny"}, names)
}

// This test shows that creating many different testdbs in parallel is quite
// fast. It creates and destroys 20 databases concurrently.
func TestParallel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	for i := 0; i < 20; i++ {
		t.Run(fmt.Sprintf("subtest_%d", i), func(t *testing.T) {
			t.Parallel()
			db := New(t)

			var count int
			err := db.QueryRowContext(ctx, "SELECT COUNT(*) from cats").Scan(&count)
			assert.Nil(t, err)
			assert.Equal(t, 2, count)
		})
	}
}

func TestDifferentHashesAlwaysResultInDifferentDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbconf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	// These two migrators have different hashes and they create databases with different schemas.
	// The xxx schema contains a table xxx, the yyy schema contains a table yyy.
	xxxm := &sqlMigrator{
		migrations: []string{
			"CREATE TABLE xxx (id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY)",
		},
	}
	yyym := &sqlMigrator{
		migrations: []string{
			"CREATE TABLE yyy (id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY)",
		},
	}
	// These two migrators should have different hashes.
	yyyh, err := yyym.Hash()
	assert.Nil(t, err)
	xxxh, err := xxxm.Hash()
	assert.Nil(t, err)
	assert.NotEqual(t, yyyh, xxxh)

	// Create two databases. Because their migrator hashes differ, each gets its
	// own template database with its own schema.
	xxxdb := pgtestdb.New(t, dbconf, xxxm)
	yyydb := pgtestdb.New(t, dbconf, yyym)

	var countXXX int
	err = xxxdb.QueryRowContext(ctx, "select count(*) from xxx").Scan(&countXXX)
	if check.Nil(t, err) {
		check.Equal(t, 0, countXXX)
	}
	var countYYY int
	err = yyydb.QueryRowContext(ctx, "select count(*) from yyy").Scan(&countYYY)
	if check.Nil(t, err) {
		check.Equal(t, 0, countYYY)
	}
}

// This test confirms that due to pgtestdb's locking strategy, even a migrator
// that uses advisory locks and runs a migration with "CREATE INDEX CONCURRENTLY"
// will succeed. pgtestdb will take an advisory lock on the primary database
// that it is connected to, NOT on the template database. This means that there
// is only ever one migrator running on the template database at a time, and there
// will never be any other migrators waiting or potentially contending an advisory
// lock on that database.
//
// Normally, if you have two connections to a database (c1 and c2), and they are
// contending an advisory lock, attempting to CREATE INDEX CONCURRENTLY will
// cause a deadlock error:
//
//	C1: SELECT pg_advisory_lock(1111) -- returns OK
//	C2: SELECT pg_advisory_lock(1111) -- hangs indefinitely, waiting on C1
//	C1: CREATE INDEX CONCURRENTLY ... -- fails with warning about deadlock, waiting on
//	                                  -- the C2 virtual transaction!
//
// Here, that's not an issue because template creation happens at most once, so
// C2, which is a second connection to the template database, will never exist.
func TestMigrationWithConcurrentCreate(t *testing.T) {
	t.Parallel()
	config := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	migrator := &sqlMigrator{
		migrations: []string{
			"CREATE TABLE users (id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY)",
			"CREATE INDEX CONCURRENTLY example_concurrent_index ON users (id)",
		},
	}
	for i := 0; i < 10; i++ {
		t.Run(fmt.Sprintf("subtest_%d", i), func(t *testing.T) {
			t.Parallel()
			_ = pgtestdb.New(t, config, migrator)
		})
	}
}

func TestDefaultRolePreventsCreateExtensionWithSuperuserPrivileges(t *testing.T) {
	t.Parallel()
	config := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	migrator := &sqlMigrator{
		migrations: []string{
			// This requires SUPERUSER permissions, but by default
			// the connection has the capabilities "NOSUPERUSER NOCREATEROLE NOCREATEDB",
			// so this statement should fail.
			"CREATE EXTENSION pg_stat_statements;",
		},
	}
	tt := &MockT{}
	_ = pgtestdb.New(tt, config, migrator)
	tt.DoCleanup()
	assert.True(t, tt.Failed())
	assert.Equal(t, 1, len(tt.Errors))
	check.True(t, strings.Contains(tt.Errors[0], "permission denied to create extension"))
}

func TestCustomRoleAllowsCreateExtensionWithSuperuserPrivileges(t *testing.T) {
	t.Parallel()
	config := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
		TestRole: &pgtestdb.Role{
			Username:     "pgtestdb-superuser",
			Password:     pgtestdb.DefaultRolePassword,
			Capabilities: "SUPERUSER",
		},
	}
	migrator := &sqlMigrator{
		migrations: []string{
			// This will work since the migrations will be run with a role that
			// has SUPERUSER permissions.
			"CREATE EXTENSION pg_stat_statements;",
		},
	}
	_ = pgtestdb.New(t, config, migrator)
}

// pgtestdb.New should be able to connect with either lib/pq or pgx/stdlib.
func TestWithLibPqAndPgxStdlibDrivers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	baseConfig := pgtestdb.Config{
		User:     "postgres",
		Password: "password",
		Host:     "localhost",
		Port:     "5433",
		Options:  "sslmode=disable",
	}
	pgxConfig := baseConfig
	pgxConfig.DriverName = "pgx"
	pqConfig := baseConfig
	pqConfig.DriverName = "postgres"

	migrator := defaultMigrator()
	for i := 0; i < 10; i++ {
		t.Run(fmt.Sprintf("subtest_pgx_%d", i), func(t *testing.T) {
			t.Parallel()
			db := pgtestdb.New(t, pgxConfig, migrator)
			check.Equal(t, "*stdlib.Driver", fmt.Sprintf("%T", db.Driver()))
			assert.Nil(t, db.PingContext(ctx))
			var count int
			assert.Nil(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cats").Scan(&count))
			check.Equal(t, 2, count)
		})
	}
	for i := 0; i < 10; i++ {
		t.Run(fmt.Sprintf("subtest_pq_%d", i), func(t *testing.T) {
			t.Parallel()
			db := pgtestdb.New(t, pqConfig, migrator)
			check.Equal(t, "*pq.Driver", fmt.Sprintf("%T", db.Driver()))
			assert.Nil(t, db.PingContext(ctx))
			var count int
			assert.Nil(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM cats").Scan(&count))
			check.Equal(t, 2, count)
		})
	}
}

func TestEnsureUserRoleTransitionABA(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	roleID, err := randid.New()
	assert.Nil(t, err)
	roleName := "pgtdb_aba_" + roleID

	t.Cleanup(func() {
		adminConf := pgtestdb.Config{
			DriverName: "pgx",
			User:       "postgres",
			Password:   "password",
			Host:       "localhost",
			Port:       "5433",
			Options:    "sslmode=disable",
		}
		adminDB, err := adminConf.Connect()
		if err != nil {
			return
		}
		defer adminDB.Close()
		_, _ = adminDB.ExecContext(ctx, fmt.Sprintf(`DROP ROLE IF EXISTS "%s"`, roleName))
	})

	for _, pass := range []string{"pass-a", "pass-b", "pass-a"} {
		conf := pgtestdb.Config{
			DriverName: "pgx",
			User:       "postgres",
			Password:   "password",
			Host:       "localhost",
			Port:       "5433",
			Options:    "sslmode=disable",
			TestRole: &pgtestdb.Role{
				Username:     roleName,
				Password:     pass,
				Capabilities: pgtestdb.DefaultRoleCapabilities,
			},
		}
		db := pgtestdb.New(t, conf, pgtestdb.NoopMigrator{})
		assert.Nil(t, db.PingContext(ctx))
	}
}

// defaultMigrator is an implementation of the Migrator interface, and will
// create a `migrations` table and a `cats` table, with some data.
func defaultMigrator() pgtestdb.Migrator {
	return &sqlMigrator{
		migrations: []string{`
			-- as if this were a real migrations tool that kept track of migrations
			CREATE TABLE migrations (
				id TEXT PRIMARY KEY,
				applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			);
			-- the "migration"
			CREATE TABLE cats (
				id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
				name text
			);
			INSERT INTO cats (name)
			VALUES ('daisy'), ('sunny');	
			-- recordkeeping
			INSERT INTO migrations (id)
			VALUES ('cats_0001');
		`},
	}
}

func TestDefaultDroppingBehaviorFailsWithOpenConnections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
		// ForceTerminateConnections defaults to false
	}
	var migrator pgtestdb.Migrator = pgtestdb.NoopMigrator{}

	tt := &MockT{}
	db := pgtestdb.New(tt, conf, migrator)
	db.SetMaxOpenConns(1)
	var dbName string
	assert.Nil(t, db.QueryRowContext(ctx, "SELECT current_database()").Scan(&dbName))
	// Intentionally hold the connection open by beginning a transaction and
	// then never terminating it. Since `ForceTerminateConnections == false`,
	// pgtestdb will error during its cleanup phase, and will mark the test as
	// failed.
	tx, err := db.Begin()
	assert.Nil(t, err)
	tt.DoCleanup()
	assert.True(t, tt.Failed())
	assert.Equal(t, 1, len(tt.Errors))
	check.True(t, strings.Contains(tt.Errors[0], "could not drop test database"))
	check.True(t, strings.Contains(tt.Errors[0], "is being accessed by other users"))

	// Clean up the leaked transaction, connection, and instance database.
	_ = tx.Rollback()
	_ = db.Close()
	dropTestDatabase(t, ctx, conf, dbName)
}

func TestForceTerminateConnectionsWorksCorrectly(t *testing.T) {
	t.Parallel()
	conf := pgtestdb.Config{
		DriverName:                "pgx",
		User:                      "postgres",
		Password:                  "password",
		Host:                      "localhost",
		Port:                      "5433",
		Options:                   "sslmode=disable",
		ForceTerminateConnections: true,
	}
	var migrator pgtestdb.Migrator = pgtestdb.NoopMigrator{}
	tt := &MockT{}
	db := pgtestdb.New(tt, conf, migrator)
	db.SetMaxOpenConns(1)
	// Intentionally hold the connection open by beginning a transaction and
	// then never terminating it. Since `ForceTerminateConnections == true`,
	// pgtestdb will force-terminate this connection during its cleanup phase
	// and the test will complete successfully.
	tx, err := db.Begin()
	assert.Nil(t, err)
	_ = tx
	tt.DoCleanup()
	assert.False(t, tt.Failed())
}

func TestInstanceCleanupOnPassAndFail(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}

	t.Run("passing test drops instance database", func(t *testing.T) {
		t.Parallel()
		tt := &MockT{}
		cfg := pgtestdb.Custom(tt, conf, pgtestdb.NoopMigrator{})
		assert.False(t, tt.Failed())
		assert.True(t, databaseExists(t, ctx, conf, cfg.Database))

		tt.DoCleanup()
		assert.False(t, tt.Failed())
		check.False(t, databaseExists(t, ctx, conf, cfg.Database))
	})

	t.Run("failing test retains instance database", func(t *testing.T) {
		t.Parallel()
		tt := &MockT{}
		cfg := pgtestdb.Custom(tt, conf, pgtestdb.NoopMigrator{})
		assert.False(t, tt.Failed())
		assert.True(t, databaseExists(t, ctx, conf, cfg.Database))

		tt.Fatalf("simulated test failure")
		tt.DoCleanup()
		check.True(t, databaseExists(t, ctx, conf, cfg.Database))

		// Manually clean up the retained instance database.
		dropTestDatabase(t, ctx, conf, cfg.Database)
		check.False(t, databaseExists(t, ctx, conf, cfg.Database))
	})
}

func TestEnsureTemplateRecoversBrokenTemplate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}
	id, err := randid.New()
	assert.Nil(t, err)

	migrator := &sqlMigrator{
		migrations: []string{
			fmt.Sprintf("CREATE TABLE recovered_%s (id INT PRIMARY KEY)", id),
		},
	}
	mhash, err := migrator.Hash()
	assert.Nil(t, err)
	role := pgtestdb.DefaultRole()
	tplHash := common.NewRecursiveHash(
		common.Field("Username", role.Username),
		common.Field("Password", role.Password),
		common.Field("Capabilities", role.Capabilities),
		common.Field("MigratorHash", mhash),
	).String()
	tplName := "testdb_tpl_" + tplHash

	baseDB, err := conf.Connect()
	assert.Nil(t, err)
	defer func() {
		check.Nil(t, baseDB.Close())
	}()

	// Pre-create a broken template database with datistemplate = false.
	_, err = baseDB.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE "%s"`, tplName))
	assert.Nil(t, err)
	t.Cleanup(func() {
		cleanupDB, err := conf.Connect()
		if !check.Nil(t, err) {
			return
		}
		defer func() {
			check.Nil(t, cleanupDB.Close())
		}()
		_, err = cleanupDB.ExecContext(ctx, fmt.Sprintf(`ALTER DATABASE "%s" WITH IS_TEMPLATE = false`, tplName))
		check.Nil(t, err)
		_, err = cleanupDB.ExecContext(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s"`, tplName))
		check.Nil(t, err)
	})

	// pgtestdb.New should drop the broken template, recreate and migrate it,
	// mark datistemplate = true, and clone a working instance.
	db := pgtestdb.New(t, conf, migrator)
	var isTemplate bool
	err = baseDB.QueryRowContext(
		ctx,
		"SELECT datistemplate FROM pg_database WHERE datname = $1",
		tplName,
	).Scan(&isTemplate)
	assert.Nil(t, err)
	check.True(t, isTemplate)

	var count int
	err = db.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM recovered_%s", id)).Scan(&count)
	assert.Nil(t, err)
	check.Equal(t, 0, count)
}

func TestEnsureUserAtomicFailureRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	id, err := randid.New()
	assert.Nil(t, err)
	username := "pgtdb_atomic_" + id

	baseConf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}

	// First attempt with invalid capabilities should fail atomically without
	// leaving behind a half-created role.
	badConf := baseConf
	badConf.TestRole = &pgtestdb.Role{
		Username:     username,
		Password:     pgtestdb.DefaultRolePassword,
		Capabilities: "NOT_A_VALID_CAPABILITY",
	}
	tt := &MockT{}
	_ = pgtestdb.New(tt, badConf, pgtestdb.NoopMigrator{})
	tt.DoCleanup()
	assert.True(t, tt.Failed())
	assert.Equal(t, 1, len(tt.Errors))
	check.True(t, strings.Contains(tt.Errors[0], "failed to create role"))

	baseDB, err := baseConf.Connect()
	assert.Nil(t, err)
	defer func() {
		check.Nil(t, baseDB.Close())
	}()
	var roleExists bool
	err = baseDB.QueryRowContext(
		ctx,
		"SELECT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = $1)",
		username,
	).Scan(&roleExists)
	assert.Nil(t, err)
	check.False(t, roleExists)

	// Second attempt with valid capabilities should succeed cleanly.
	goodRole := pgtestdb.Role{
		Username:     username,
		Password:     `p'a\ss@/?#`,
		Capabilities: pgtestdb.DefaultRoleCapabilities,
	}
	goodConf := baseConf
	goodConf.TestRole = &goodRole

	mhash, err := pgtestdb.NoopMigrator{}.Hash()
	assert.Nil(t, err)
	tplHash := common.NewRecursiveHash(
		common.Field("Username", goodRole.Username),
		common.Field("Password", goodRole.Password),
		common.Field("Capabilities", goodRole.Capabilities),
		common.Field("MigratorHash", mhash),
	).String()
	tplName := "testdb_tpl_" + tplHash

	// Register template and role cleanup BEFORE pgtestdb.New so LIFO runs
	// pgtestdb's instance drop first, then drops the template and role.
	t.Cleanup(func() {
		cleanupDB, err := baseConf.Connect()
		if !check.Nil(t, err) {
			return
		}
		defer func() {
			check.Nil(t, cleanupDB.Close())
		}()
		_, err = cleanupDB.ExecContext(ctx, fmt.Sprintf(`ALTER DATABASE "%s" WITH IS_TEMPLATE = false`, tplName))
		check.Nil(t, err)
		_, err = cleanupDB.ExecContext(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s"`, tplName))
		check.Nil(t, err)
		_, err = cleanupDB.ExecContext(ctx, fmt.Sprintf(`DROP ROLE IF EXISTS "%s"`, username))
		check.Nil(t, err)
	})

	db := pgtestdb.New(t, goodConf, pgtestdb.NoopMigrator{})
	assert.Nil(t, db.PingContext(ctx))
}

func databaseExists(t *testing.T, ctx context.Context, conf pgtestdb.Config, dbName string) bool {
	t.Helper()
	baseDB, err := conf.Connect()
	assert.Nil(t, err)
	defer func() {
		check.Nil(t, baseDB.Close())
	}()
	var exists bool
	err = baseDB.QueryRowContext(
		ctx,
		"SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)",
		dbName,
	).Scan(&exists)
	assert.Nil(t, err)
	return exists
}

func dropTestDatabase(t *testing.T, ctx context.Context, conf pgtestdb.Config, dbName string) {
	t.Helper()
	baseDB, err := conf.Connect()
	assert.Nil(t, err)
	defer func() {
		check.Nil(t, baseDB.Close())
	}()
	_, err = baseDB.ExecContext(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s"`, dbName))
	assert.Nil(t, err)
}

// sqlMigrator is a test helper that satisfies the pgtestdb.Migrator interface.
type sqlMigrator struct {
	migrations []string
}

func (s *sqlMigrator) Hash() (string, error) {
	hash := common.NewRecursiveHash()
	for _, migration := range s.migrations {
		hash.Add([]byte(migration))
	}
	return hash.String(), nil
}

func (s *sqlMigrator) Migrate(ctx context.Context, db *sql.DB, _ pgtestdb.Config) error {
	return sessionlock.With(ctx, db, "test-sql-migrator", func(conn *sql.Conn) error {
		for _, migration := range s.migrations {
			if _, err := conn.ExecContext(ctx, migration); err != nil {
				return err
			}
		}
		return nil
	})
}

// MockT implements the `TB` interface so that we can check to see if a test
// "would have failed".
type MockT struct {
	failed   bool
	Errors   []string
	Logs     []string
	cleanups []func()
}

func (t *MockT) Fatalf(format string, args ...any) {
	t.failed = true
	t.Errors = append(t.Errors, fmt.Sprintf(format, args...))
}

func (t *MockT) Logf(format string, args ...any) {
	t.Logs = append(t.Logs, fmt.Sprintf(format, args...))
}

func (*MockT) Helper() {
	// no-op
}

func (t *MockT) Cleanup(f func()) {
	t.cleanups = append(t.cleanups, f)
}

func (t *MockT) DoCleanup() {
	for i := len(t.cleanups) - 1; i >= 0; i-- {
		t.cleanups[i]()
	}
}

func (t *MockT) Failed() bool {
	return t.failed
}
