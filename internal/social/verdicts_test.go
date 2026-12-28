package social_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/social"
)

// feeds is every answer that depends on matching.
func (e *env) feeds() string {
	e.t.Helper()
	var out []any
	for _, q := range []social.MentionQuery{{IncludeHidden: true}, {Status: "possible"}, {Topic: "keys", IncludeHidden: true}, {Sort: "engagement"}} {
		out = append(out, e.mentions(q))
	}
	d, err := e.svc.Digest(e.ctx, social.DigestQuery{Day: "2026-11-18"})
	if err != nil {
		e.t.Fatal(err)
	}
	out = append(out, d)
	for _, in := range []social.MatchingInput{{Mode: "all", Topics: []string{}}, {Mode: "custom", Topics: []string{"football"}}, {Mode: "focused", Topics: []string{}}} {
		p, err := e.svc.PreviewMatching(e.ctx, in)
		if err != nil {
			e.t.Fatal(err)
		}
		out = append(out, p)
	}
	b, err := json.Marshal(out)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func (e *env) tick() {
	e.t.Helper()
	if err := e.svc.Tick(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(e.ctx, sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

// verdictPosts covers every kind of evidence, and none.
func verdictPosts(e *env) {
	e.exec(`UPDATE instance_settings SET social_enabled = false`)
	for i, text := range []string{
		"unkey at the football match", "Unkey API keys rotate fast", "see (unkey.dev)", "Merci @unkeydev!", "Unkey Cloud just shipped",
		"We switched to Unkey", "unkey weather report", "Unkey vs Vercel", "unkey SDK for rate limits",
		"unkey or Zuplo", "unkey by the tennis courts",
	} {
		e.post([]string{"priya", "sam", "li"}[i%3], text, i)
	}
	e.exec(`UPDATE social_mention SET network = 'reddit', url = 'https://www.reddit.com/r/golang/comments/' || id WHERE id % 3 = 0`)
	e.exec(`UPDATE social_mention SET linked_hosts = '{docs.unkey.com}' WHERE text LIKE '%weather%'`)
}

// check compares every answer with the one given with nothing stored,
// first with the verdicts as the change left them and then refreshed.
func (e *env) check(change string) string {
	e.t.Helper()
	left := e.feeds()
	e.tick()
	if n := e.count(`SELECT count(*) FROM social_mention m LEFT JOIN social_verdict v ON v.mention_id = m.id AND v.seen_at = m.last_seen_at WHERE v.mention_id IS NULL`); n != 0 {
		e.t.Errorf("%s: %d posts without a verdict after a tick", change, n)
	}
	if n := e.count(`SELECT count(DISTINCT rules) FROM social_verdict`); n > 1 {
		e.t.Errorf("%s: verdicts under %d sets of rules after a tick", change, n)
	}
	refreshed := e.feeds()
	e.exec(`TRUNCATE social_verdict`)
	want := e.feeds()
	e.tick()
	if left != want {
		e.t.Errorf("%s: before the refresh\n got %s\nwant %s", change, left, want)
	}
	if refreshed != want {
		e.t.Errorf("%s: after the refresh\n got %s\nwant %s", change, refreshed, want)
	}
	return want
}

func TestVerdictsNeverOutliveWhatTheyWereJudgedBy(t *testing.T) {
	e := unkey(t)
	verdictPosts(e)
	var filters []int64
	filter := func(kind social.FilterKind, mode social.FilterMode, value string) func() error {
		return func() error {
			f, err := e.svc.AddFilter(e.ctx, social.FilterInput{Kind: kind, Mode: mode, Value: value})
			if len(filters) == 0 || filters[len(filters)-1] != f.ID {
				filters = append(filters, f.ID)
			}
			return err
		}
	}
	unfilter := func() error {
		id := filters[len(filters)-1]
		filters = filters[:len(filters)-1]
		return e.svc.RemoveFilter(e.ctx, id)
	}
	matching := func(mode string, topics ...string) func() error {
		return func() error {
			_, err := e.svc.PutMatching(e.ctx, social.MatchingInput{Mode: mode, Topics: append([]string{}, topics...)})
			return err
		}
	}
	sql := func(sql string) func() error {
		return func() error { _, err := e.db.Exec(e.ctx, sql); return err }
	}
	e.tick()
	last := e.check("first refresh")
	for _, c := range []struct {
		name string
		edit func() error
	}{
		{"leave out a topic", filter(social.Topic, social.LeaveOut, "weather")},
		{"turn it into an only topic", filter(social.Topic, social.Only, "weather")},
		{"another only topic", filter(social.Topic, social.Only, "keys")},
		{"remove a topic", unfilter},
		{"remove the other", unfilter},
		{"only a subreddit", filter(social.Subreddit, social.Only, "rust")},
		{"leave the subreddit out", filter(social.Subreddit, social.LeaveOut, "golang")},
		{"remove a subreddit", unfilter},
		{"custom mode", matching("custom", "football")},
		{"focused mode with a topic", matching("focused", "football")},
		{"all mode", matching("all", "football")},
		{"focused mode", matching("focused")},
		{"a competitor", func() error { _, err := e.cfg.UpsertBrand(e.ctx, config.BrandInput{Name: "Zuplo"}); return err }},
		{"questions", sql(`UPDATE question SET group_name = 'Tennis courts' WHERE ord = 1`)},
		{"leave out an account", sql(`INSERT INTO social_left_out (network, handle, label) VALUES ('x', 'sam', 'Team')`)},
		{"hide a post", sql(`UPDATE social_mention SET decision = 'hide' WHERE text LIKE '%Vercel%'`)},
		{"keep a post", sql(`UPDATE social_mention SET decision = 'keep' WHERE text LIKE '%football%'`)},
		{"undo reviews", sql(`UPDATE social_mention SET decision = 'auto'`)},
		{"brand domains and aliases", sql(`UPDATE brand SET domains = '{unkey.com}', aliases = '{}' WHERE kind = 'self'`)},
		{"brand name", sql(`UPDATE brand SET name = 'Vaultly' WHERE kind = 'self'`)},
		{"search terms", sql(`UPDATE instance_settings SET social_terms = '{football match}'`)},
	} {
		if err := c.edit(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := e.check(c.name)
		if got == last {
			t.Errorf("%s changed no answer, so it proves nothing", c.name)
		}
		last = got
	}
}

// A release without social_verdict writes posts with this same upsert.
func TestVerdictsFollowThePost(t *testing.T) {
	e := unkey(t)
	e.exec(`UPDATE instance_settings SET social_enabled = false`)
	id := e.post("priya", "unkey at the match", 1)
	e.tick()
	for _, c := range []struct{ text, hosts, status string }{
		{"unkey docs at the match", "{}", "relevant"},
		{"unkey at the match", "{}", "possible"},
		{"unkey at the match", "{docs.unkey.dev}", "relevant"},
		{"unkey at the match", "{}", "possible"},
	} {
		e.now = e.now.Add(time.Hour)
		e.exec(`INSERT INTO social_mention (network, post_id, url, author_handle, text, posted_at, term, first_seen_at, last_seen_at, linked_hosts)
			VALUES ('x', 'unkey at the match', 'https://x.com/priya/status/1', 'priya', $1, $2, 'Unkey', $2, $2, $3::text::text[])
			ON CONFLICT (network, post_id) DO UPDATE SET text = excluded.text, linked_hosts = excluded.linked_hosts, last_seen_at = excluded.last_seen_at`,
			c.text, e.now, c.hosts)
		for _, when := range []string{"before", "after"} {
			if l := e.mentions(social.MentionQuery{Status: c.status}); len(l.Mentions) != 1 || l.Mentions[0].ID != id {
				t.Errorf("%q linking %s is not %s %s the refresh: %+v", c.text, c.hosts, c.status, when, l)
			}
			e.tick()
		}
	}
}

// Two replicas on different releases, an edit during a refresh and one
// killed half way all leave a mix of verdicts that hold and ones that do
// not. Only a verdict that matches both the rules and the post counts.
func TestReadsIgnoreVerdictsThatDoNotHold(t *testing.T) {
	e := unkey(t)
	verdictPosts(e)
	want := e.feeds()
	e.tick()
	e.exec(`UPDATE social_verdict SET excluded = 'topic wrong', off_topic = true, direct = 'Wrong', context = 'Wrong'`)
	if e.feeds() == want {
		t.Fatal("reads do not use verdicts that hold")
	}
	e.exec(`UPDATE social_verdict SET rules = '\x00' WHERE mention_id % 3 = 0`)
	e.exec(`UPDATE social_verdict SET seen_at = seen_at - interval '1 microsecond' WHERE mention_id % 3 = 1`)
	e.exec(`DELETE FROM social_verdict WHERE mention_id % 3 = 2`)
	if got := e.feeds(); got != want {
		t.Errorf("mixed verdicts:\n got %s\nwant %s", got, want)
	}
	e.tick()
	if n := e.count(`SELECT count(*) FROM social_verdict WHERE direct = 'Wrong'`); n != 0 {
		t.Errorf("the next refresh left %d stale verdicts", n)
	}
	if got := e.feeds(); got != want {
		t.Errorf("refreshed verdicts:\n got %s\nwant %s", got, want)
	}
}

// Rules change and posts arrive between fetches, which are hours apart.
func TestIdleTickStoresMissingVerdicts(t *testing.T) {
	e := newEnv(t, false)
	e.tick()
	e.tick()
	fetches := e.count(`SELECT count(*) FROM job_run WHERE job = 'social_fetch'`)
	posts := e.count(`SELECT count(*) FROM social_mention`)
	if n := e.count(`SELECT count(*) FROM social_verdict`); fetches != 1 || posts == 0 || n != posts {
		t.Fatalf("after %d fetches, %d of %d posts have a verdict", fetches, n, posts)
	}
	e.exec(`DELETE FROM social_verdict WHERE mention_id = (SELECT min(id) FROM social_mention)`)
	e.post("priya", "Northwind at the match", 1)
	if _, err := e.svc.PutMatching(e.ctx, social.MatchingInput{Mode: "custom", Topics: []string{"match"}}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if n := e.count(`SELECT count(*) FROM social_verdict WHERE rules = (SELECT rules FROM social_verdict ORDER BY mention_id DESC LIMIT 1)`); n != posts+1 {
		t.Errorf("an idle tick left %d of %d posts judged by the current rules", n, posts+1)
	}
	if n := e.count(`SELECT count(*) FROM social_verdict WHERE context = 'Topic · match'`); n != 1 {
		t.Errorf("%d posts have the new topic, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM job_run WHERE job = 'social_fetch'`); n != fetches {
		t.Errorf("the tick fetched, so it was not idle")
	}
}
