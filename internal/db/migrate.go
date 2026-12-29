// Package db applies the embedded SQL migrations at startup and routes
// each query to its entity's tables.
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql migrations/entity/*.sql
var migrations embed.FS

const migrateLock = `SELECT pg_advisory_xact_lock(hashtext('byname.migrate'))`

// Migrate applies every migrations/NNN_*.sql not yet recorded in
// schema_migrations, in name order, then every migrations/entity file
// to each entity that has not recorded it in entity_migration. What is
// recorded is read once for all of them, so an up-to-date database costs
// a few round trips however many files and entities it has. Each missing
// file runs in its own transaction holding the migrate lock, so replicas
// booting together apply each file exactly once and the losers wait, then
// find nothing to do. A file that cannot get a table lock is rolled back
// and run again, as retryLocked says. Files are never edited after release;
// a change is a new file.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	// Startup DDL and waits for another replica's migration use the
	// caller's startup context, independent of runtime query limits.
	ctx = context.WithValue(ctx, migrationKey{}, true)
	if err := MigrateThrough(ctx, pool, ""); err != nil {
		return err
	}
	return migrateEntities(ctx, pool)
}

// MigrateThrough applies the global track only, stopping after the file
// named last, such as 016_social_filters.sql, so a test can build a
// database as an earlier release left it. An empty last applies every
// global file.
func MigrateThrough(ctx context.Context, pool *pgxpool.Pool, last string) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	if last != "" {
		i := slices.Index(names, "migrations/"+last)
		if i < 0 {
			return fmt.Errorf("no migration %s", last)
		}
		names = names[:i+1]
	}
	applied, err := appliedFiles(ctx, pool)
	if err != nil {
		return fmt.Errorf("read the applied migrations: %w", err)
	}
	for _, name := range names {
		if slices.Contains(applied, name) {
			continue
		}
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		if err := retryLocked(ctx, pool, name, string(sql), func(tx pgx.Tx, sql string) error {
			return apply(ctx, tx, name, sql)
		}); err != nil {
			return fmt.Errorf("migrate %s: %w", name, err)
		}
	}
	return nil
}

// appliedFiles are the global files schema_migrations records. A row
// commits with its file and is never removed, so a file listed here needs
// no lock. One that is not may be another replica's work in progress:
// apply looks again under the lock.
func appliedFiles(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return nil, err
	}
	var names []string
	err := pool.QueryRow(ctx, `SELECT ARRAY(SELECT name FROM schema_migrations)`).Scan(&names)
	return names, err
}

// A migration waiting for a table lock makes every later read of that table
// wait behind it, on the replica still serving. So it waits tableLockWait,
// then lets the reads through before it tries again.
const (
	tableLockWait = 300 * time.Millisecond
	// longLockWait outlasts reads that overlap without a gap, and
	// deadlock_timeout, after which Postgres cancels an autovacuum that is
	// in the way.
	longLockWait = 5 * time.Second
)

// lockReportEvery is how often a blocked migration logs what is in its way.
// One blocked for longer than that also tries less often.
var lockReportEvery = 30 * time.Second

// retryLocked runs f, which applies the file name, in a transaction. When
// the file cannot get a lock in time, the transaction rolls back, which also
// frees the migrate lock for other replicas, and under Migrate it runs again
// after a pause for as long as ctx lasts: exiting would only restart the
// replica into the same wait. Any other caller gets the error at once.
//
// The limit is set by the SQL f gets, so it never covers the wait for the
// migrate lock, which lasts as long as another replica's migration.
func retryLocked(ctx context.Context, pool Pool, name, sql string, f func(tx pgx.Tx, sql string) error) error {
	// The first pauses are short: most often a read was just finishing.
	wait, pause, maxPause := tableLockWait, 100*time.Millisecond, time.Second
	var reported time.Time
	for {
		start := time.Now()
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return f(tx, fmt.Sprintf("SET LOCAL lock_timeout = %d;\n%s", wait.Milliseconds(), sql))
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "55P03" && pg.Code != "40P01" || ctx.Value(migrationKey{}) == nil {
			return err
		}
		took := time.Since(start)
		wait = tableLockWait
		if took > wait+time.Second {
			// Running a backfill again holds its tables for longer than
			// waiting for the lock that came after it.
			wait = longLockWait
		}
		if time.Since(reported) >= lockReportEvery {
			var by []string
			var vacuum, long bool
			if err := pool.QueryRow(ctx, lockHolders, sql).Scan(&by, &vacuum, &long); err != nil {
				slog.WarnContext(ctx, "could not read what blocks a migration", "err", err)
			}
			slog.WarnContext(ctx, "a migration is waiting for other transactions to release its tables; it keeps trying", "file", name, "held_by", by)
			first := reported.IsZero()
			if !first {
				maxPause = 5 * time.Second
			}
			// Waiting longer does not help against a transaction that stays.
			if vacuum || !first && !long {
				wait = longLockWait
			}
			reported = time.Now()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		pause = min(2*pause, maxPause)
	}
}

// lockHolders describes the transactions that hold a table named in the
// migration $1, whether all of them are autovacuums, which have no user, and
// whether another one is older than any read a replica allows. A role that
// may not see other sessions' details still gets each pid and its tables.
const lockHolders = `SELECT coalesce(array_agg(format('pid %s (%s, %s, open %s s): %s', pid, app, state, coalesce(age::text, '?'), tables)), '{}'),
		coalesce(bool_and(vacuum), false), coalesce(bool_or(age > 15 AND NOT vacuum), false)
	FROM (SELECT l.pid, coalesce(nullif(a.application_name, ''), a.backend_type, 'unnamed') AS app, coalesce(a.state, '-') AS state,
			extract(epoch FROM clock_timestamp() - a.xact_start)::int AS age, a.pid IS NOT NULL AND a.usesysid IS NULL AS vacuum,
			string_agg(DISTINCT l.relation::regclass::text, ', ') AS tables
		FROM pg_locks l
		JOIN pg_class c ON c.oid = l.relation
		LEFT JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE l.granted AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
			AND l.pid IS DISTINCT FROM pg_backend_pid() AND $1 ~ ('\m' || c.relname || '\M')
		GROUP BY l.pid, a.application_name, a.backend_type, a.state, a.xact_start, a.pid, a.usesysid) held`

func apply(ctx context.Context, tx pgx.Tx, name, sql string) error {
	if _, err := tx.Exec(ctx, migrateLock); err != nil {
		return err
	}
	// CREATE TABLE IF NOT EXISTS needs CREATE on the schema even when the
	// table exists, so a role that only reads and writes data could not
	// start on an up-to-date database.
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec(ctx, `CREATE TABLE schema_migrations (
			name       text PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return err
		}
	}
	var applied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	if name == "migrations/019_entities.sql" {
		var schema string
		if err := tx.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
			return err
		}
		if entitySchema.MatchString(schema) && schema != "entity_1" {
			return fmt.Errorf("installation schema %q conflicts with the reserved entity_<id> namespace; rename it and update search_path before upgrading", schema)
		}
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name)
	return err
}

type entityFile struct{ name, sql string }

func entityFiles() ([]entityFile, error) {
	names, err := fs.Glob(migrations, "migrations/entity/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	files := make([]entityFile, len(names))
	for i, name := range names {
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files[i] = entityFile{path.Base(name), string(sql)}
	}
	return files, nil
}

func migrateEntities(ctx context.Context, pool Pool) error {
	all, err := Entities(ctx, pool)
	if err != nil {
		return err
	}
	migrated, err := MigratedEntities(ctx, pool)
	if err != nil {
		return err
	}
	for _, w := range all {
		if migrated[w.ID] {
			continue
		}
		if err := MigrateEntity(ctx, pool, w); err != nil {
			return err
		}
	}
	return nil
}

// MigrateEntity applies every migrations/entity file w has not
// recorded, each in its own transaction holding the migrate lock, as
// Migrate does at start. An entity another replica's older binary made
// lacks the files only this binary has.
func MigrateEntity(ctx context.Context, pool Pool, w Entity) error {
	missing, err := missingEntityFiles(ctx, pool, w.ID)
	if err != nil {
		return err
	}
	for _, f := range missing {
		if err := retryLocked(ctx, pool, f.name, f.sql, func(tx pgx.Tx, sql string) error {
			if _, err := tx.Exec(ctx, migrateLock); err != nil {
				return err
			}
			return applyEntityLocked(ctx, tx, w, entityFile{f.name, sql})
		}); err != nil {
			return fmt.Errorf("migrate entity %s with %s: %w", w.Slug, f.name, err)
		}
	}
	return nil
}

// MigratedEntities is EntityMigrated for every entity at once: the ids of
// those that have recorded every migrations/entity file this binary has.
// Files only a newer binary has do not count.
func MigratedEntities(ctx context.Context, pool Pool) (map[int64]bool, error) {
	files, err := entityFiles()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.name
	}
	rows, err := pool.Query(ctx, `SELECT entity_id FROM entity_migration WHERE name = ANY ($1) GROUP BY entity_id HAVING count(*) = $2`, names, len(names))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	migrated := make(map[int64]bool, len(ids))
	for _, id := range ids {
		migrated[id] = true
	}
	return migrated, err
}

// EntityMigrated reports whether the entity with id has recorded
// every migrations/entity file this binary has.
func EntityMigrated(ctx context.Context, pool Pool, id int64) (bool, error) {
	missing, err := missingEntityFiles(ctx, pool, id)
	return len(missing) == 0, err
}

func missingEntityFiles(ctx context.Context, pool Pool, id int64) ([]entityFile, error) {
	files, err := entityFiles()
	if err != nil {
		return nil, err
	}
	var applied []string
	if err := pool.QueryRow(ctx, `SELECT ARRAY(SELECT name FROM entity_migration WHERE entity_id = $1)`, id).Scan(&applied); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(f entityFile) bool { return slices.Contains(applied, f.name) }), nil
}

func applyEntityLocked(ctx context.Context, tx pgx.Tx, w Entity, f entityFile) error {
	var applied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entity_migration WHERE entity_id = $1 AND name = $2)`,
		w.ID, f.name).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	if w.Schema != Home {
		// A schema dropped since w was read would leave the install's own
		// first on the path, and the file would change the first entity's
		// tables instead.
		var first string
		if err := tx.QueryRow(ctx, setPath, pgx.Identifier{w.Schema.String()}.Sanitize(), true).Scan(nil, &first); err != nil {
			return err
		}
		if first != w.Schema.String() {
			return fmt.Errorf("db: entity schema %s is missing or not usable", w.Schema)
		}
	}
	if _, err := tx.Exec(ctx, f.sql); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO entity_migration (entity_id, name) VALUES ($1, $2)`, w.ID, f.name)
	return err
}
