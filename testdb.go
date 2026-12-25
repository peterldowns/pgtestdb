package pgtestdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/peterldowns/pgtestdb/internal/once"
	"github.com/peterldowns/pgtestdb/internal/randid"
	"github.com/peterldowns/pgtestdb/internal/sessionlock"
	"github.com/peterldowns/pgtestdb/migrators/common"
)

const (
	// DefaultRoleUsername is the default name for the role that is created and
	// used to create and connect to each test database.
	DefaultRoleUsername = "pgtdbuser"
	// DefaultRolePassword is the default password for the role that is created and
	// used to create and connect to each test database.
	DefaultRolePassword = "pgtdbpass"
	// DefaultRoleCapabilities is the default set of capabilities for the role
	// that is created and used to create and connect to each test database.
	// This is locked down by default, and will not allow the creation of
	// extensions.
	DefaultRoleCapabilities = "NOSUPERUSER NOCREATEDB NOCREATEROLE"
	// Deprecated: prefer [DefaultRoleUsername].
	TestUser = DefaultRoleUsername
	// Deprecated: prefer [DefaultRolePassword].
	TestPassword = DefaultRolePassword
)

// DefaultRole returns the default Role used to create and connect to the
// template database and each test database.  It is a function, not a struct, to
// prevent accidental overriding.
func DefaultRole() Role {
	return Role{
		Username:     DefaultRoleUsername,
		Password:     DefaultRolePassword,
		Capabilities: DefaultRoleCapabilities,
	}
}

// Config contains the details needed to connect to a postgres server/database.
type Config struct {
	DriverName string // the name of a driver to use when calling sql.Open() to connect to a database, "pgx" (pgx) or "postgres" (lib/pq)
	Host       string // the host of the database, "localhost"
	Port       string // the port of the database, "5433"
	User       string // the user to connect as, "postgres"
	Password   string // the password to connect with, "password"
	Database   string // the database to connect to, "postgres"
	Options    string // URL-formatted additional options to pass in the connection string, "sslmode=disable&something=value"
	// TestRole is the role used to create and connect to the template database
	// and each test database. If not provided, defaults to [DefaultRole].  The
	// capabilities of this role should match the capabilities of the role that
	// your application uses to connect to its database and run migrations.
	TestRole *Role
	// If true, ForceTerminateConnections will force-disconnect any remaining
	// database connections prior to dropping the test database. This may be
	// necessary if your code leaks database connections, intentionally or
	// unintentionally. By default, if you leak a connection to a test database,
	// pgtestdb will be unable to drop the database, and the test will be failed
	// with a warning.
	ForceTerminateConnections bool
}

// Role contains the details of a postgres role (user) that will be used
// when creating and connecting to the template and test databases.
type Role struct {
	// The username for the role, defaults to [DefaultRoleUsername].
	Username string
	// The password for the role, defaults to [DefaultRolePassword].
	Password string
	// The capabilities that will be granted to the role, defaults to
	// [DefaultRoleCapabilities].
	Capabilities string
}

// URL returns a postgres connection string in the format
// "postgres://user:password@host:port/database?options=..."
func (c Config) URL() string {
	u := url.URL{
		Scheme:   "postgres",
		RawQuery: c.Options,
	}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else if c.User != "" {
		u.User = url.User(c.User)
	}
	switch {
	case c.Port != "":
		host := strings.TrimSuffix(strings.TrimPrefix(c.Host, "["), "]")
		u.Host = net.JoinHostPort(host, c.Port)
	case strings.Contains(c.Host, ":") && !strings.HasPrefix(c.Host, "["):
		u.Host = "[" + c.Host + "]"
	default:
		u.Host = c.Host
	}
	if c.Database != "" {
		u.Path = "/" + c.Database
		u.RawPath = "/" + url.PathEscape(c.Database)
	} else {
		u.Path = "/"
	}
	return u.String()
}

// Connect calls `sql.Open()` and connects to the database.
func (c Config) Connect() (*sql.DB, error) {
	db, err := sql.Open(c.DriverName, c.URL())
	if err != nil {
		return nil, err
	}
	return db, nil
}

// A Migrator is necessary to provision the database that will be used as a template
// for each test.
type Migrator interface {
	// Hash should return a unique identifier derived from the state of the database
	// after it has been fully migrated. For instance, it may return a hash of all
	// of the migration names and contents.
	//
	// pgtestdb will use the returned Hash to identify a template database. If a
	// Migrator returns a Hash that has already been used to create a template
	// database, it is assumed that the database need not be recreated since it
	// would result in the same schema and data.
	Hash() (string, error)

	// Migrate is a function that actually performs the schema and data
	// migrations to provision a template database. The connection given to this
	// function is to an entirely new, empty, database. Migrate will be called
	// only once, when the template database is being created.
	Migrate(context.Context, *sql.DB, Config) error
}

// TB is a subset of the `testing.TB` testing interface implemented by
// `*testing.T`, `*testing.B`, and `*testing.F`, so you can use pgtestdb to get
// a database for tests, benchmarks, and fuzzes. It contains only the methods
// actually needed by pgtestdb, defined so that we can more easily mock it.
type TB interface {
	Cleanup(func())
	Failed() bool
	Fatalf(format string, args ...any)
	Helper()
	Logf(format string, args ...any)
}

// New connects to a postgres server and creates and connects to a fresh
// database instance. This database is migrated by the given
// migrator, by get-or-creating a template database and then cloning it. This is
// a concurrency-safe primitive. If there is an error creating the database, the
// test will be immediately failed with `t.Fatalf()`.
//
// If this method succeeds, it will `t.Log()` the connection string to the
// created database, so that if your test fails, you can connect to the database
// manually and see what happened.
//
// If this method succeeds and your test succeeds, the database will be removed
// as part of the test cleanup process.
//
// `TB` is a subset of the `testing.TB` testing interface implemented by
// `*testing.T`, `*testing.B`, and `*testing.F`, so you can use pgtestdb to get
// a database for tests, benchmarks, and fuzzes.
func New(t TB, conf Config, migrator Migrator) *sql.DB {
	t.Helper()
	instance := create(t, conf, migrator)
	if instance == nil {
		return nil // unreachable
	}
	db, err := instance.Connect()
	if err != nil {
		t.Fatalf("failed to connect to instance: %v", err)
		return nil // unreachable
	}
	registerCleanup(t, conf, instance, db)
	return db
}

// Custom is like [New] but after creating the new database instance, it closes
// any connections and returns the configuration details of that database so
// that the caller can connect to it explicitly, potentially via a different SQL
// interface.
func Custom(t TB, conf Config, migrator Migrator) *Config {
	t.Helper()
	instance := create(t, conf, migrator)
	if instance == nil {
		return nil // unreachable
	}
	registerCleanup(t, conf, instance, nil)
	return instance
}

// create contains the shared instance-creation implementation of [New] and
// [Custom], and is responsible for actually creating the instance database to
// be used by a testcase.
//
// create will use at most one connection to the underlying database at any
// given time.
func create(t TB, conf Config, migrator Migrator) *Config {
	t.Helper()
	ctx := context.Background()
	instance, err := createInstanceConfig(ctx, conf, migrator)
	if err != nil {
		t.Fatalf("%v", err)
		return nil // unreachable
	}
	t.Logf("testdbconf: %s", instance.URL())
	return instance
}

func createInstanceConfig(ctx context.Context, conf Config, migrator Migrator) (instance *Config, finalErr error) {
	baseDB, err := conf.Connect()
	if err != nil {
		return nil, fmt.Errorf("could not connect to database: %w", err)
	}
	defer func() {
		if err := baseDB.Close(); err != nil {
			finalErr = errors.Join(finalErr, fmt.Errorf("could not close base database: '%s': %w", conf.Database, err))
		}
	}()

	// From this point onward, all functions assume that `conf.TestRole` is not nil.
	// We default to the role returned by [DefaultRole].
	if conf.TestRole == nil {
		role := DefaultRole()
		conf.TestRole = &role
	}
	if err := ensureUser(ctx, baseDB, conf); err != nil {
		return nil, fmt.Errorf("could not create pgtestdb user: %w", err)
	}

	template, err := getOrCreateTemplate(ctx, baseDB, conf, migrator)
	if err != nil {
		return nil, err
	}

	instance, err = createInstance(ctx, baseDB, conf, *template)
	if err != nil {
		return nil, fmt.Errorf("failed to create instance: %w", err)
	}
	return instance, nil
}

func registerCleanup(t TB, conf Config, instance *Config, db *sql.DB) {
	t.Cleanup(func() {
		var closeErr error
		if db != nil {
			if err := db.Close(); err != nil {
				closeErr = fmt.Errorf("could not close test database: '%s': %w", instance.Database, err)
			}
		}

		// If the test failed, leave the instance around for further investigation.
		if t.Failed() {
			if closeErr != nil {
				t.Fatalf("%v", closeErr)
			}
			return
		}

		// Otherwise, reconnect to the basedb and remove the instance from the server.
		dropErr := func() (finalErr error) {
			ctx := context.Background()
			baseDB, err := conf.Connect()
			if err != nil {
				return fmt.Errorf("could not connect to database: '%s': %w", conf.Database, err)
			}
			defer func() {
				if err := baseDB.Close(); err != nil {
					finalErr = errors.Join(finalErr, fmt.Errorf("could not close base database: '%s': %w", conf.Database, err))
				}
			}()

			if conf.ForceTerminateConnections {
				const termConnections = `SELECT pg_terminate_backend(pg_stat_activity.pid)
					FROM pg_stat_activity
					WHERE pg_stat_activity.datname = $1
					AND pid <> pg_backend_pid();`
				if _, err := baseDB.ExecContext(ctx, termConnections, instance.Database); err != nil {
					return fmt.Errorf("could not terminate open connections on database '%s': %w", instance.Database, err)
				}
			}

			query := fmt.Sprintf("DROP DATABASE IF EXISTS %s", quoteIdent(instance.Database))
			if _, err := baseDB.ExecContext(ctx, query); err != nil {
				if !conf.ForceTerminateConnections {
					t.Logf("pgtestdb failed to clean up the test database because there are still open connections to it.")
					t.Logf("This usually means that your code is leaking database connections, which is usually bad.")
					t.Logf("If you would like pgtestdb to force-terminate any open connections at the end of the testcase, set `ForceTerminateConnections = true` on your `pgtestdb.Config`")
				}
				return fmt.Errorf("could not drop test database '%s': %w", instance.Database, err)
			}
			return nil
		}()

		if err := errors.Join(closeErr, dropErr); err != nil {
			t.Fatalf("%v", err)
		}
	})
}

type userKey struct {
	host     string
	port     string
	username string
}

type userRoleState struct {
	password     string
	capabilities string
}

type userEntry struct {
	mu          sync.Mutex
	initialized bool
	state       userRoleState
}

// users tracks the last-applied role credentials and capabilities per
// (host, port, username) so repeated calls with identical role settings skip
// redundant DDL while role transitions (including A -> B -> A) still re-apply
// ALTER ROLE. Different calls to pgtestdb can specify different roles, and
// each will be created safely no matter how many different programs or test
// suites run at once, thanks to the use of session locks.
var users sync.Map //nolint:gochecknoglobals

func ensureUser(
	ctx context.Context,
	baseDB *sql.DB,
	conf Config,
) error {
	role := *conf.TestRole
	key := userKey{
		host:     conf.Host,
		port:     conf.Port,
		username: role.Username,
	}
	desired := userRoleState{
		password:     role.Password,
		capabilities: role.Capabilities,
	}
	val, _ := users.LoadOrStore(key, &userEntry{})
	entry := val.(*userEntry)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.initialized && entry.state == desired {
		return nil
	}
	err := sessionlock.With(ctx, baseDB, "role:"+role.Username, func(conn *sql.Conn) error {
		// Get-or-create a role/user dedicated to connecting to these test databases.
		var roleExists bool
		query := "SELECT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = $1)"
		if err := conn.QueryRowContext(ctx, query, role.Username).Scan(&roleExists); err != nil {
			return fmt.Errorf("failed to detect if role %s exists: %w", role.Username, err)
		}
		if !roleExists {
			query = fmt.Sprintf(
				"CREATE ROLE %s WITH LOGIN PASSWORD %s %s",
				quoteIdent(role.Username),
				quoteLiteral(role.Password),
				role.Capabilities,
			)
			if _, err := conn.ExecContext(ctx, query); err != nil {
				return fmt.Errorf("failed to create role %s: %w", role.Username, err)
			}
			return nil
		}
		query = fmt.Sprintf(
			"ALTER ROLE %s WITH LOGIN PASSWORD %s %s",
			quoteIdent(role.Username),
			quoteLiteral(role.Password),
			role.Capabilities,
		)
		if _, err := conn.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("failed to alter role %s: %w", role.Username, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	entry.initialized = true
	entry.state = desired
	return nil
}

// templateState keeps the state of a single template, so that each program only
// attempts to create/migrate the template at most once.
type templateState struct {
	conf Config
	hash string
}

type templateKey struct {
	host string
	port string
	hash string
}

var templates once.Map[templateKey, templateState] = once.NewMap[templateKey, templateState]() //nolint:gochecknoglobals

// getOrCreateTemplate will get-or-create a template, synchronizing at
// the golang level (with the templates map, so that each template is
// get-or-created at most once) and at the postgres level (with advisory locks,
// so that there are no conflicts between multiple programs trying to create the
// template.)
//
// If there was a database error during template creation, the templates map
// caches that error, so subsequent attempts to access the template from within
// the same golang program will return that error.
//
// This means that:
// - migrations are only run once per template per golang program / package under test.
// - you don't need to manually clear out "broken" templates between test suite runs.
func getOrCreateTemplate(
	ctx context.Context,
	baseDB *sql.DB,
	dbconf Config,
	migrator Migrator,
) (*templateState, error) {
	mhash, err := migrator.Hash()
	if err != nil {
		return nil, fmt.Errorf("failed to calculate template hash: %w", err)
	}
	// The migrator Hash() implementation is included, along with the role
	// details, so that if the user runs tests in parallel with different role
	// information, they each get their own database.
	hash := common.NewRecursiveHash(
		common.Field("Username", dbconf.TestRole.Username),
		common.Field("Password", dbconf.TestRole.Password),
		common.Field("Capabilities", dbconf.TestRole.Capabilities),
		common.Field("MigratorHash", mhash),
	).String()

	key := templateKey{
		host: dbconf.Host,
		port: dbconf.Port,
		hash: hash,
	}
	return templates.Set(key, func() (*templateState, error) {
		// This function runs once per program, but only synchronizes access
		// within a single program. When running larger test suites, each
		// package's tests may run in parallel, which means this does not
		// perfectly synchronize interaction with the database.
		roleCopy := *dbconf.TestRole
		state := templateState{
			hash: hash,
			conf: dbconf,
		}
		state.conf.TestRole = &roleCopy
		state.conf.User = roleCopy.Username
		state.conf.Password = roleCopy.Password
		state.conf.Database = fmt.Sprintf("testdb_tpl_%s", hash)
		// sessionlock synchronizes the creation of the template with a
		// session-scoped advisory lock.
		err := sessionlock.With(ctx, baseDB, state.conf.Database, func(conn *sql.Conn) error {
			return ensureTemplate(ctx, conn, migrator, state)
		})
		if err != nil {
			return nil, err
		}
		return &state, nil
	})
}

// ensureTemplate uses the 'datistemplate' column to mark a template as having
// been successfully created, and does not set 'datistemplate = true' until the
// database has been successfully created and migrated. If it finds a template
// database where 'datistemplate = false', it drops and then attempts to
// recreate that database.
func ensureTemplate(
	ctx context.Context,
	conn *sql.Conn,
	migrator Migrator,
	state templateState,
) (finalErr error) {
	// If the template database already exists, and is marked as a template,
	// there is no more work to be done.
	var templateExists bool
	query := "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1 AND datistemplate = true)"
	if err := conn.QueryRowContext(ctx, query, state.conf.Database).Scan(&templateExists); err != nil {
		return fmt.Errorf("failed to check if template %s already exists: %w", state.conf.Database, err)
	}
	if templateExists {
		return nil
	}

	// If the template database already exists, but it is not marked as a
	// template, there was a failure at some point during the creation process
	// so it needs to be deleted.
	query = fmt.Sprintf("DROP DATABASE IF EXISTS %s", quoteIdent(state.conf.Database))
	if _, err := conn.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("failed to drop broken template %s: %w", state.conf.Database, err)
	}

	query = fmt.Sprintf(
		"CREATE DATABASE %s OWNER %s",
		quoteIdent(state.conf.Database),
		quoteIdent(state.conf.User),
	)
	if _, err := conn.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("failed to create template %s: %w", state.conf.Database, err)
	}

	// Connect to the template.
	template, err := state.conf.Connect()
	if err != nil {
		return fmt.Errorf("failed to connect to template %s: %w", state.conf.Database, err)
	}
	defer func() {
		if err := template.Close(); err != nil {
			finalErr = errors.Join(finalErr, fmt.Errorf("failed to close template %s: %w", state.conf.Database, err))
		}
	}()

	// Apply the Migrator logic one time, when creating the template. If this
	// fails, the template will remain and the developer can connect to it and
	// investigate the failure. Subsequent attempts to create the template will
	// remove it, since it didn't get marked as complete (datistemplate=true).
	if err := migrator.Migrate(ctx, template, state.conf); err != nil {
		return fmt.Errorf("failed to migrator.Migrate template %s: %w", state.conf.Database, err)
	}

	// Finalize the creation of the template by marking it as a template.
	query = fmt.Sprintf("ALTER DATABASE %s WITH IS_TEMPLATE = true", quoteIdent(state.conf.Database))
	if _, err := conn.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("failed to confirm template %s: %w", state.conf.Database, err)
	}
	return nil
}

// createInstance creates a new test database instance by cloning a template.
func createInstance(
	ctx context.Context,
	baseDB *sql.DB,
	conf Config,
	template templateState,
) (*Config, error) {
	id, err := randid.New()
	if err != nil {
		return nil, fmt.Errorf("failed to generate random instance id: %w", err)
	}
	// Start from the caller's Config so per-caller DriverName, Options, and
	// ForceTerminateConnections are preserved even when reusing a cached template.
	testConf := conf
	roleCopy := *conf.TestRole
	testConf.TestRole = &roleCopy
	testConf.User = roleCopy.Username
	testConf.Password = roleCopy.Password
	testConf.Database = fmt.Sprintf(
		"testdb_tpl_%s_inst_%s",
		template.hash,
		id,
	)
	query := fmt.Sprintf(
		"CREATE DATABASE %s WITH TEMPLATE %s OWNER %s",
		quoteIdent(testConf.Database),
		quoteIdent(template.conf.Database),
		quoteIdent(testConf.User),
	)
	if _, err := baseDB.ExecContext(ctx, query); err != nil {
		return nil, fmt.Errorf("failed to create instance from template %s: %w", template.conf.Database, err)
	}
	return &testConf, nil
}

// quoteIdent quotes a PostgreSQL identifier by wrapping it in double quotes
// and doubling any embedded double quotes.
func quoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// quoteLiteral quotes a PostgreSQL string literal by escaping single quotes
// (and backslashes using escape string syntax when present).
func quoteLiteral(literal string) string {
	if strings.ContainsRune(literal, '\\') {
		escaped := strings.ReplaceAll(literal, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `'`, `''`)
		return `E'` + escaped + `'`
	}
	return `'` + strings.ReplaceAll(literal, `'`, `''`) + `'`
}

// NoopMigrator fulfills the Migrator interface but does absolutely nothing.
// You can use this to get empty databases in your tests, or if you are trying
// out pgtestdb and aren't sure which migrator to use yet.
//
// For more documentation on migrators, see
// https://github.com/peterldowns/pgtestdb#pgtestdbmigrator
type NoopMigrator struct{}

func (NoopMigrator) Hash() (string, error) {
	return "noop", nil
}

func (NoopMigrator) Migrate(_ context.Context, _ *sql.DB, _ Config) error {
	return nil
}
