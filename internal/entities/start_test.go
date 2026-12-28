package entities

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/secretbox"
	"github.com/unkeyed/byname/internal/testdb"
)

type trips struct{ n atomic.Int32 }

func (c *trips) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}
func (c *trips) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (c *trips) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	c.n.Add(1)
	return ctx
}
func (c *trips) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (c *trips) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// A start on an up-to-date database makes the same number of calls for
// one entity as for a full check transaction of them, so a distant database
// does not make each entity cost seconds.
func TestOpenAsksForAllEntitiesTogether(t *testing.T) {
	ctx := context.Background()
	admin := testdb.New(t)
	count := func(entities int) int32 {
		t.Helper()
		cfg := admin.Config().Copy()
		c := &trips{}
		cfg.ConnConfig.Tracer = c
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		r, err := Open(ctx, pool, opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.byID) != entities {
			t.Fatalf("%d entities live, want %d", len(r.byID), entities)
		}
		return c.n.Load()
	}
	one := count(1)
	for i := 1; i < checkSize; i++ {
		makeEntity(t, admin, i)
	}
	if many := count(checkSize); many != one {
		t.Fatalf("Open made %d database calls with %d entities and %d with one, want the same", many, checkSize, one)
	}
}

func makeEntity(t *testing.T, pool *pgxpool.Pool, i int) db.Entity {
	t.Helper()
	w, err := db.CreateEntity(context.Background(), pool, fmt.Sprintf("Brand %d", i), fmt.Sprintf("brand-%d", i))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func testBox(t *testing.T, keys ...byte) *secretbox.Box {
	t.Helper()
	raw := make([][]byte, len(keys))
	for i, k := range keys {
		raw[i] = bytes.Repeat([]byte{k}, 32)
	}
	b, err := secretbox.New(raw[0], raw[1:]...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every kind of secret an entity stores, with the context it is sealed for.
var sealedSecrets = []struct{ name, context, insert, read string }{
	{"search", "gsc:service_account", `INSERT INTO search_connection (provider, method, ciphertext) VALUES ('google', 'service_account', $1)`,
		`SELECT ciphertext FROM search_connection`},
	{"repo", "changes:github-token", `INSERT INTO repo_connection (owner, name, ciphertext) VALUES ('o', 'r', $1)`,
		`SELECT ciphertext FROM repo_connection`},
	{"mcp", "mcpgrade:grant", `UPDATE instance_settings SET mcp_server_url = 'https://mcp.example.com', mcp_server_auth = $1`,
		`SELECT mcp_server_auth FROM instance_settings`},
	{"channel", "notification_channel:webhook", `INSERT INTO notification_channel (name, kind, ciphertext) VALUES ('n', 'webhook', $1)`,
		`SELECT ciphertext FROM notification_channel`},
}

// A start finds the entities with something to do among many that have
// nothing: each kind of secret under the previous key, a secret stored
// before encryption, and a question whose flag is out of date, in the
// first entity and in others on both sides of a check transaction's end.
func TestOpenBringsEveryStaleEntityUpToDate(t *testing.T) {
	ctx := context.Background()
	admin := testdb.New(t)
	previous, rotated, current := testBox(t, 1), testBox(t, 2, 1), testBox(t, 2)

	pools := []db.Pool{db.In(admin, db.Home)}
	for i := 1; i < checkSize+7; i++ {
		pools = append(pools, db.In(admin, makeEntity(t, admin, i).Schema))
	}
	exec := func(p db.Pool, sql string, args ...any) {
		t.Helper()
		if _, err := p.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for at, p := range pools {
		// One kind of secret is under the previous key, and in every fifth
		// entity none is.
		for k, s := range sealedSecrets {
			value := current.Seal("plain", s.context)
			if at%5 == k {
				value = previous.Seal("plain", s.context)
			}
			if at == 4 && s.name == "channel" {
				value = "plain"
			}
			exec(p, s.insert, value)
		}
		exec(p, `INSERT INTO brand (name, kind) VALUES ('Northwind', 'self')`)
		// Two entities' only stale value is a flag, one each way.
		exec(p, `WITH s AS (INSERT INTO question_set (version) VALUES (1) RETURNING id)
			INSERT INTO question (set_id, ord, group_name, text, names_brand)
			SELECT id, 1, 'g', 'Is Northwind any good?', $1::boolean FROM s
			UNION ALL SELECT id, 2, 'g', 'Which tool is the best?', $2::boolean FROM s`, at != 9, at == 29)
	}

	o := opts
	o.Secrets = rotated
	if _, err := Open(ctx, admin, o); err != nil {
		t.Fatal(err)
	}
	for at, p := range pools {
		for _, s := range sealedSecrets {
			var value string
			if err := p.QueryRow(ctx, s.read).Scan(&value); err != nil {
				t.Fatal(err)
			}
			if got, err := current.Open(value, s.context); err != nil || got != "plain" {
				t.Errorf("entity %d: %s secret opens with the new key alone as %q, %v", at, s.name, got, err)
			}
		}
		var right bool
		if err := p.QueryRow(ctx, `SELECT bool_and(names_brand = (ord = 1)) FROM question`).Scan(&right); err != nil || !right {
			t.Errorf("entity %d: a question naming its brand is marked wrong (%v)", at, err)
		}
	}
}

// A key that opens nothing stops the start and names each entity, whatever
// kind of secret it holds, and leaves the secret as it was.
func TestOpenWithTheWrongKeyNamesTheEntity(t *testing.T) {
	ctx := context.Background()
	admin := testdb.New(t)
	makeEntity(t, admin, 0)
	sealed := make([]string, len(sealedSecrets))
	pools := make([]db.Pool, len(sealedSecrets))
	for i, s := range sealedSecrets {
		pools[i] = db.In(admin, makeEntity(t, admin, i+1).Schema)
		sealed[i] = testBox(t, 1).Seal("plain", s.context)
		if _, err := pools[i].Exec(ctx, s.insert, sealed[i]); err != nil {
			t.Fatal(err)
		}
	}
	o := opts
	o.Secrets = testBox(t, 3)
	_, err := Open(ctx, admin, o)
	if err == nil {
		t.Fatal("Open succeeded with a key that opens no stored secret")
	}
	for i, s := range sealedSecrets {
		if !strings.Contains(err.Error(), fmt.Sprintf("entity brand-%d: encrypt", i+1)) {
			t.Errorf("the error does not name brand-%d: %v", i+1, err)
		}
		var now string
		if err := pools[i].QueryRow(ctx, s.read).Scan(&now); err != nil || now != sealed[i] {
			t.Errorf("%s secret changed under the wrong key (%v)", s.name, err)
		}
	}
	if strings.Contains(err.Error(), "brand-0:") {
		t.Errorf("the error names an entity with no secrets: %v", err)
	}
}

// An entity whose schema is gone fails the shared check. Its neighbours
// still go live, and it is never taken for the first entity.
func TestAMissingSchemaStopsOnlyItsEntity(t *testing.T) {
	ctx := context.Background()
	admin := testdb.New(t)
	r, err := Open(ctx, admin, opts)
	if err != nil {
		t.Fatal(err)
	}
	a, broken, b := makeEntity(t, admin, 1), makeEntity(t, admin, 2), makeEntity(t, admin, 3)
	if _, err := admin.Exec(ctx, `DROP SCHEMA `+broken.Schema.String()+` CASCADE`); err != nil {
		t.Fatal(err)
	}
	if err := r.Refresh(ctx); err == nil || !strings.Contains(err.Error(), "schema "+broken.Schema.String()+" is missing") {
		t.Fatalf("Refresh = %v, want an error naming the missing schema", err)
	}
	for _, w := range []db.Entity{a, broken, b} {
		if _, live := r.Live(w.Slug); live != (w.ID != broken.ID) {
			t.Errorf("%s live = %v", w.Slug, live)
		}
	}
}
