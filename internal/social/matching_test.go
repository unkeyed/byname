package social_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/db"
	"github.com/unkeyed/byname/internal/social"
	"github.com/unkeyed/byname/internal/testdb"
)

func unkey(t *testing.T) *env {
	t.Helper()
	e := newEnv(t, true)
	st := checkstest.Settings()
	st.Brand = config.SelfBrand{Name: "Unkey", Domains: []string{"unkey.com", "unkey.dev"}, Aliases: []string{"Unkey Cloud", "@unkeydev"}}
	if _, err := e.cfg.PutSettings(e.ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := e.cfg.UpsertBrand(e.ctx, config.BrandInput{Name: "Vercel"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.cfg.PutQuestions(e.ctx, config.QuestionsInput{Questions: []config.QuestionInput{
		{Group: "API keys", Text: "How do I rotate API keys with Unkey?"},
		{Group: "Rate limiting", Text: "Which rate limiting tools are best for SaaS developers?"},
		{Group: "Comparisons", Text: "What is the best alternative to Unkey?"},
	}}); err != nil {
		t.Fatal(err)
	}
	e.put(social.SettingsInput{})
	return e
}

func (e *env) post(handle, text string, likes int) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(e.ctx, `INSERT INTO social_mention
		(network, post_id, url, author_handle, text, posted_at, term, likes, first_seen_at, last_seen_at)
		VALUES ('x', $1, 'https://x.com/'||$2||'/status/1', $2, $1, $3, 'Unkey', $4, $3, $3) RETURNING id`,
		text, handle, e.now, likes).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) review(id int64, decision string) {
	e.t.Helper()
	out, err := e.svc.ReviewMentions(e.ctx, social.ReviewInput{Reviews: []social.Review{{ID: id, Decision: decision}}})
	if err != nil || out.Reviewed != 1 {
		e.t.Fatalf("review = %+v, %v", out, err)
	}
}

func TestFocusedFeedSeparatesNamesFromProductContext(t *testing.T) {
	e := unkey(t)
	s, err := e.svc.Settings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Matching.Mode != "focused" || !slices.Contains(s.Matching.Suggested, "API") || !slices.Contains(s.Matching.Suggested, "Rate limiting") {
		t.Fatalf("matching defaults = %+v", s.Matching)
	}
	for _, word := range []string{"unkey", "best", "comparisons", "which", "keys", "limiting"} {
		if slices.ContainsFunc(s.Matching.Suggested, func(v string) bool { return strings.EqualFold(v, word) }) {
			t.Errorf("unhelpful suggestion %q in %v", word, s.Matching.Suggested)
		}
	}
	// The same account can discuss an unrelated subject and the product.
	unrelated := []string{
		"kal unkey ghar gaye the", "Unkey liye best hai", "I heard unkey at the match",
		"#unkey", "Unkey!", "https://unkey.com.example.org", "see not-unkey.com",
		"unkey @unkey.other", "unkey foo@unkey", "unkey https://other.org/unkey.com", "unkey capillary", "unkey APIsomething",
		"unkey lost the keys", "an SDK in a different conversation about unkey", "unkey pricingless", "support@unkey.dev", "unkey @unkey.dev.example.org",
	}
	for _, text := range unrelated {
		e.post("priya", text, 50000)
	}
	about := []string{
		"UNKEY API keys rotate fast", "हमने Unkey की API आज़माई", "unkey rate-limiting worked",
		"Unkey vs Vercel", "Merci @Unkey!", "https://docs.unkey.com/start", "see (unkey.dev)",
		"Unkey Cloud just shipped", "unkey @unkeydev", "unkey.com.", "Unkey’s SDK is tiny", "We switched to Unkey", "Rethinking the rate limits for Unkey",
		"We use Unkey to manage APIs", "Merci @unkey.dev",
	}
	for i, text := range about {
		e.post("priya", text, i)
	}
	l := e.mentions(social.MentionQuery{Sort: "engagement", Limit: 2, Offset: 1})
	if l.Total != len(about) || l.Hidden != len(unrelated) || l.Possible != l.Hidden || len(l.Mentions) != 2 || l.Mentions[0].Text != about[len(about)-2] {
		t.Errorf("page = %+v", l)
	}
	for _, m := range e.mentions(social.MentionQuery{IncludeHidden: true}).Mentions {
		if m.Hidden != slices.Contains(unrelated, m.Text) || (m.Status == "possible") != m.Hidden || m.Reason == "" {
			t.Errorf("%q classified as %s (%s)", m.Text, m.Status, m.Reason)
		}
	}
	if empty := e.mentions(social.MentionQuery{Status: "hidden"}); len(empty.Mentions) != 0 || empty.Total != l.Total || empty.Possible != l.Possible {
		t.Fatalf("empty hidden page lost totals: %+v", empty)
	}
	if page := e.mentions(social.MentionQuery{Status: "possible", Search: "GhAr"}); len(page.Mentions) != 1 || page.Total != 0 || page.Possible != 1 {
		t.Fatalf("name-only search: %+v", page)
	}
	if byHandle := e.mentions(social.MentionQuery{Search: "@PRIYA"}); byHandle.Total != len(about) || byHandle.Possible != len(unrelated) {
		t.Fatal("search should recognize author handles as displayed")
	}
	if page := e.mentions(social.MentionQuery{Search: "%"}); page.Total+page.Hidden != 0 {
		t.Fatal("search interpreted a wildcard")
	}
	d, err := e.svc.Digest(e.ctx, social.DigestQuery{Day: "2026-11-18"})
	if err != nil || d.Mentions != len(about) || d.Possible != len(unrelated) || len(d.Networks) != 1 || len(d.Networks[0].Top) != 5 ||
		d.Networks[0].Top[0].Text != about[len(about)-1] || len(d.NewAuthors) != 1 || d.NewAuthors[0].Mentions != len(about) {
		t.Fatalf("digest included unrelated posts: %+v, %v", d, err)
	}
}

func TestMatchingPreviewAndChangesApplyToHistory(t *testing.T) {
	e := unkey(t)
	e.post("one", "Unkey for the gateway", 1)
	e.post("two", "Unkey API", 2)
	e.post("three", "thanks @unkey", 3)
	e.post("four", "unkey gatewayish", 4)
	e.post("five", "unkey c++", 5)
	in := social.MatchingInput{Mode: "custom", Topics: []string{" gateway ", "GATEWAY", "C++"}}
	preview, err := e.svc.PreviewMatching(e.ctx, in)
	if err != nil || preview.Total != 3 || preview.Possible != 2 || preview.Added != 2 || preview.Removed != 1 || len(preview.Examples) != 3 {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if l := e.mentions(social.MentionQuery{}); l.Total != 2 || l.Possible != 3 {
		t.Fatalf("preview changed the live list: %+v", l)
	}
	saved, err := e.svc.PutMatching(e.ctx, in)
	if err != nil || !slices.Equal(saved.Topics, []string{"gateway", "C++"}) {
		t.Fatalf("save: %+v, %v", saved, err)
	}
	if l := e.mentions(social.MentionQuery{}); l.Counts != preview.Counts {
		t.Fatalf("saved counts: %+v, preview %+v", l.Counts, preview)
	}
	if _, err := e.svc.PutMatching(e.ctx, social.MatchingInput{Mode: "all", Topics: []string{}}); err != nil {
		t.Fatal(err)
	}
	if l := e.mentions(social.MentionQuery{}); l.Total != 5 || l.Hidden != 0 {
		t.Fatal(l)
	}
	if n := e.count(`SELECT count(*) FROM social_call`); n != 0 {
		t.Fatalf("changing local context made %d searches", n)
	}
}

func TestReviewIsAtomicReversibleAndHonorsExclusions(t *testing.T) {
	e := unkey(t)
	kept := e.post("one", "unkey", 0)
	hidden := e.post("two", "Unkey API", 2)
	mixed := social.ReviewInput{Reviews: []social.Review{{ID: kept, Decision: "keep"}, {ID: hidden, Decision: "hide"}}}
	for range 2 {
		if out, err := e.svc.ReviewMentions(e.ctx, mixed); err != nil || out.Reviewed != 2 {
			t.Fatalf("review: %+v, %v", out, err)
		}
	}
	bad := social.ReviewInput{Reviews: []social.Review{{ID: kept, Decision: "auto"}, {ID: 9999, Decision: "keep"}}}
	if _, err := e.svc.ReviewMentions(e.ctx, bad); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("review with a missing id: %v", err)
	}
	if l := e.mentions(social.MentionQuery{}); l.Total != 1 || l.Hidden != 1 || l.Possible != 0 || l.Mentions[0].ID != kept || l.Mentions[0].Decision != "keep" {
		t.Fatalf("bad review changed the list: %+v", l)
	}
	left, err := e.svc.LeaveOut(e.ctx, social.LeftOutInput{Network: social.X, Handle: "one", Label: "Our team"})
	if err != nil {
		t.Fatal(err)
	}
	if l := e.mentions(social.MentionQuery{Status: "hidden"}); l.Total != 0 || len(l.Mentions) != 2 || l.Mentions[1].LeftOutAs != "Our team" {
		t.Fatalf("account rule should win: %+v", l)
	}
	if err := e.svc.RemoveLeftOut(e.ctx, left.ID); err != nil {
		t.Fatal(err)
	}
	e.review(kept, "auto")
	e.review(hidden, "auto")
	if l := e.mentions(social.MentionQuery{}); l.Possible != 1 || l.Total != 1 || l.Mentions[0].ID != hidden {
		t.Fatalf("reset did not return the original results: %+v", l)
	}
}

func TestOnlyRelevantMentionsMakeAnAuthorNewOrTriggerADigest(t *testing.T) {
	e := unkey(t)
	e.post("voice", "unkey ghar", 999)
	e.review(e.post("other", "unkey API", 42), "hide")
	if _, err := e.db.Exec(e.ctx, `INSERT INTO social_call(network,route,term,tool,status,cost_usd,called_at)
		VALUES ('bluesky','direct','Unkey','search','ok',0,$1)`, e.now); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(7 * 24 * time.Hour)
	if err := e.svc.Tick(e.ctx); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM alert WHERE kind = 'social_digest'`); n != 0 {
		t.Fatalf("%d alerts in a period with no relevant posts", n)
	}
	e.post("voice", "Thanks @Unkey!", 1)
	e.post("other", "Using Unkey API keys", 2)
	d, err := e.svc.Digest(e.ctx, social.DigestQuery{Day: "2026-11-25"})
	if err != nil || len(d.NewAuthors) != 2 || d.Mentions != 2 {
		t.Fatalf("first relevant mentions: %+v, %v", d, err)
	}
}

func TestReviewSurvivesRefetch(t *testing.T) {
	e := unkey(t)
	set := func(likes int) {
		e.treg.SetBody("anyapi.x.search.posts", []byte(fmt.Sprintf(`{"output":{"data":{"items":[
			{"id":"1","text":"unkey","createdUtc":%d,"authorUsername":"dev","likeCount":%d}]}}}`, e.now.Unix(), likes)))
	}
	set(1)
	e.fetch()
	l := e.mentions(social.MentionQuery{Status: "possible", Network: social.X})
	if len(l.Mentions) != 1 {
		t.Fatal(l)
	}
	e.review(l.Mentions[0].ID, "keep")
	set(5)
	e.fetch()
	l = e.mentions(social.MentionQuery{Network: social.X})
	if l.Total != 1 || l.Mentions[0].Decision != "keep" || l.Mentions[0].Engagement.Total != 5 {
		t.Fatalf("lost the decision or stale engagement: %+v", l)
	}
}

func TestRelevanceUpgradeAndIsolation(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Through(t, "019_entities.sql")
	if _, err := pool.Exec(ctx, `INSERT INTO brand(name,kind,domains) VALUES ('Unkey','self','{unkey.com}');
		INSERT INTO social_mention(network,post_id,url,author_handle,text,posted_at,term,first_seen_at,last_seen_at)
		VALUES ('x','legacy','','one','unkey',now(),'Unkey',now(),now())`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	home := social.New(pool, nil, social.Options{})
	l, err := home.Mentions(ctx, social.MentionQuery{Status: "possible"})
	if err != nil || l.Possible != 1 || len(l.Mentions) != 1 || l.Mentions[0].Decision != "auto" {
		t.Fatalf("old post after upgrade: %+v, %v", l, err)
	}
	second := testdb.Entity(t, pool)
	if _, err := second.Exec(ctx, `INSERT INTO social_mention(network,post_id,url,author_handle,text,posted_at,term,first_seen_at,last_seen_at)
		VALUES ('x','legacy','','one','unkey',now(),'Unkey',now(),now())`); err != nil {
		t.Fatal(err)
	}
	other := social.New(second, nil, social.Options{})
	if _, err := other.PutMatching(ctx, social.MatchingInput{Mode: "all", Topics: []string{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := other.ReviewMentions(ctx, social.ReviewInput{Reviews: []social.Review{{ID: l.Mentions[0].ID, Decision: "hide"}}}); err != nil {
		t.Fatal(err)
	}
	if got, err := home.Mentions(ctx, social.MentionQuery{}); err != nil || got.Possible != 1 || got.Total != 0 {
		t.Fatalf("another entity changed matching or decisions: %+v, %v", got, err)
	}
}

func TestFocusedMatchingFollowsTheEntityAndItsCurrentQuestions(t *testing.T) {
	e := newEnv(t, true)
	st := checkstest.Settings()
	st.Brand = config.SelfBrand{Name: "Delta", Domains: []string{"delta.example"}}
	if _, err := e.cfg.PutSettings(e.ctx, st); err != nil {
		t.Fatal(err)
	}
	e.put(social.SettingsInput{})
	var retired []int64
	update := func(questions ...config.QuestionInput) {
		t.Helper()
		set, err := e.cfg.PutQuestions(e.ctx, config.QuestionsInput{Questions: questions, Retired: retired})
		if err != nil {
			t.Fatal(err)
		}
		retired = nil
		for _, q := range set.Questions {
			retired = append(retired, q.ID)
		}
	}
	update(
		config.QuestionInput{Group: "Best for", Text: "What's the best airline for checked baggage?"},
		config.QuestionInput{Group: "Pricing", Text: "Which airline has the cheapest checked baggage?"},
		config.QuestionInput{Group: "Boarding pass", Text: "Can I print my boarding pass at the airport?"},
	)
	e.treg.SetBody("anyapi.x.search.posts", []byte(`{"output":{"data":{"items":[
		{"id":"1","text":"Delta lost my checked baggage","createdUtc":1795002300,"authorUsername":"flyer"},
		{"id":"2","text":"I can't find my Delta boarding pass","createdUtc":1795002310,"authorUsername":"flyer"},
		{"id":"3","text":"The Nile delta in autumn","createdUtc":1795002320,"authorUsername":"flyer","likeCount":5000},
		{"id":"4","text":"The delta between prices was small","createdUtc":1795002330,"authorUsername":"flyer"},
		{"id":"5","text":"That river delta has a high sediment load","createdUtc":1795002340,"authorUsername":"flyer"},
		{"id":"6","text":"I checked the delta in that proof","createdUtc":1795002350,"authorUsername":"flyer"}
	]}}}`))
	e.fetch()
	if list := e.mentions(social.MentionQuery{}); list.Total != 2 || list.Possible != 4 ||
		list.Mentions[0].Reason != "Topic · boarding pass" || list.Mentions[1].Reason != "Topic · checked baggage" {
		t.Fatalf("airline context: %+v", list)
	}
	update(config.QuestionInput{Group: "Sediment load", Text: "What determines the sediment load in a river?"})
	if list := e.mentions(social.MentionQuery{}); list.Total != 1 || list.Mentions[0].PostID != "5" {
		t.Fatalf("latest question set: %+v", list)
	}
	if _, err := e.svc.PutMatching(e.ctx, social.MatchingInput{Mode: "custom", Topics: []string{"boarding pass"}}); err != nil {
		t.Fatal(err)
	}
	update(config.QuestionInput{Group: "Prices", Text: "How do I compare prices over time?"})
	if list := e.mentions(social.MentionQuery{}); list.Total != 1 || list.Mentions[0].PostID != "2" {
		t.Fatalf("custom matching should stay fixed: %+v", list)
	}
}

func TestPreviewShowsSwapsButNoChangesToManualOrExcludedPosts(t *testing.T) {
	e := unkey(t)
	added := e.post("buyer", "Using the Unkey gateway", 1)
	removed := e.post("customer", "Unkey API keys", 2)
	e.post("visitor", "https://docs.unkey.dev/quickstart", 3)
	e.review(e.post("developer", "Unkey gateway", 4), "keep")
	e.review(e.post("former", "Unkey gateway?", 5), "hide")
	e.post("inside", "Unkey gateway private", 6)
	if _, err := e.svc.AddFilter(e.ctx, social.FilterInput{Kind: social.Topic, Mode: social.LeaveOut, Value: "private"}); err != nil {
		t.Fatal(err)
	}
	draft := social.MatchingInput{Mode: "custom", Topics: []string{"gateway"}}
	preview, err := e.svc.PreviewMatching(e.ctx, draft)
	if err != nil || preview.Total != 3 || preview.Hidden != 3 || preview.Possible != 1 || preview.Added != 1 || preview.Removed != 1 || len(preview.Examples) != 2 {
		t.Fatalf("swap preview: %+v, %v", preview, err)
	}
	if first, second := preview.Examples[0], preview.Examples[1]; first.ID != removed || first.Status != "possible" || first.Reason != "Topic · API keys" ||
		second.ID != added || second.Status != "relevant" || second.Reason != "Topic · gateway" {
		t.Fatalf("examples: %+v", preview.Examples)
	}
	if _, err := e.svc.PutMatching(e.ctx, draft); err != nil {
		t.Fatal(err)
	}
	after, err := e.svc.PreviewMatching(e.ctx, draft)
	if err != nil || after.Counts != preview.Counts || after.Added+after.Removed != 0 || after.Examples == nil || len(after.Examples) != 0 {
		t.Fatalf("unchanged preview: %+v, %v", after, err)
	}
}

func TestHackerNewsStoryCountsItsDestinationAndKeepsTheDiscussionLink(t *testing.T) {
	e := unkey(t)
	e.treg.SetBody("crawl4ai.hackernews.search.stories", []byte(`{"rows":[
		{"id":"42","author":"reader","created":"2026-11-17T12:00:00Z","title":"Show HN: Our new project","url":"https://Docs.Unkey.com/guide?private=value","hn_url":"https://news.ycombinator.com/item?id=42"},
		{"id":"43","author":"reader","created":"2026-11-17T11:00:00Z","title":"Another project","url":"https://unkey.com.other.org/posts"}
	]}`))
	e.fetch()
	list := e.mentions(social.MentionQuery{Network: social.HackerNews})
	if list.Total != 1 || list.Possible != 1 || list.Mentions[0].URL != "https://news.ycombinator.com/item?id=42" || list.Mentions[0].Reason != "Domain · unkey.com" {
		t.Fatalf("article and discussion links: %+v", list)
	}
	var hosts []string
	if err := e.db.QueryRow(e.ctx, `SELECT linked_hosts FROM social_mention WHERE id=$1`, list.Mentions[0].ID).Scan(&hosts); err != nil || !slices.Equal(hosts, []string{"docs.unkey.com"}) {
		t.Fatalf("stored hosts: %v, %v", hosts, err)
	}
}

func TestBrandSearchKeepsExactAliasTagsButIgnoresAuthorPermalinks(t *testing.T) {
	e := unkey(t)
	e.treg.SetBody("anyapi.x.search.posts", []byte(`{"output":{"data":{"items":[
		{"id":"1","url":"https://x.com/unkey/status/1","text":"A new API", "createdUtc":1795002300,"authorUsername":"unkey"},
		{"id":"2","text":"Thanks @unkeydev!","createdUtc":1795002310,"authorUsername":"customer"},
		{"id":"3","text":"Thanks @unkeydeveloper!","createdUtc":1795002320,"authorUsername":"customer"}
	]}}}`))
	e.fetch()
	list := e.mentions(social.MentionQuery{Network: social.X, IncludeHidden: true})
	if list.Total != 1 || list.Hidden != 0 || len(list.Mentions) != 1 || list.Mentions[0].PostID != "2" || list.Mentions[0].Reason != "Tagged · @unkeydev" {
		t.Fatalf("alias and profile gate: %+v", list)
	}
	if got := e.toolCalls("anyapi.x.search.posts"); got != 2 {
		t.Fatalf("want only the usual brand and domain calls, got %d", got)
	}
}

func TestDigestAlertOnlyQuotesRelevantPosts(t *testing.T) {
	e := unkey(t)
	e.post("reviewer", "Tried the Unkey API", 1)
	e.post("unrelated", "unkey conversational use", 2000)
	e.review(e.post("ignored", "Thanks @unkey, excluded post", 3000), "hide")
	if _, err := e.db.Exec(e.ctx, `INSERT INTO social_call(network,route,term,tool,status,cost_usd,called_at)
		VALUES ('bluesky','direct','Unkey','search','ok',0,$1)`, e.now); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.AddDate(0, 0, 7)
	if err := e.svc.Tick(e.ctx); err != nil {
		t.Fatal(err)
	}
	var payload string
	err := e.db.QueryRow(e.ctx, `SELECT payload::text FROM alert WHERE kind='social_digest'
		AND (payload->>'mentions')::int=1 AND (payload->>'possible')::int=1 AND (payload->>'hidden')::int=2
		AND (payload->>'new_authors_count')::int=1`).Scan(&payload)
	if err != nil || !strings.Contains(payload, "Tried the Unkey API") || !strings.Contains(payload, "reviewer") {
		t.Fatalf("mixed digest: %s, %v", payload, err)
	}
	for _, value := range []string{"unrelated", "ignored", "excluded post", "conversational use"} {
		if strings.Contains(payload, value) {
			t.Errorf("digest exposed %q: %s", value, payload)
		}
	}
}

func TestMatchingInputLimits(t *testing.T) {
	e := unkey(t)
	valid := []string{"API keys", "C++", "認証", strings.Repeat("界", 80)}
	for i := len(valid); i < 40; i++ {
		valid = append(valid, fmt.Sprintf("test %d", i))
	}
	for _, topics := range [][]string{nil, {""}, {" "}, {"?"}, {"---"}, {strings.Repeat("界", 81)}, append(valid, "one more")} {
		in := social.MatchingInput{Mode: "custom", Topics: topics}
		if _, err := e.svc.PreviewMatching(e.ctx, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("preview accepted %q: %v", topics, err)
		}
		if _, err := e.svc.PutMatching(e.ctx, in); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("save accepted %q: %v", topics, err)
		}
	}
	if got, err := e.svc.PutMatching(e.ctx, social.MatchingInput{Mode: "custom", Topics: valid}); err != nil || !slices.Equal(got.Topics, valid) {
		t.Fatalf("valid topics: %+v, %v", got, err)
	}
}

func TestExclusionPreviewAndSavedRuleAgree(t *testing.T) {
	e := unkey(t)
	e.post("alex", "Unkey gateway", 1)
	e.post("alexa", "Unkey gateway API", 2)
	e.post("alex", "Unkey gatewayish API", 3)
	e.review(e.post("alex", "Unkey gateway private", 4), "hide")
	if _, err := e.db.Exec(e.ctx, `INSERT INTO social_mention(network,post_id,url,author_handle,text,posted_at,term,first_seen_at,last_seen_at)
		VALUES ('reddit','1','https://reddit.com/r/webdev/comments/1','alex','Unkey gateway API',$1,'Unkey',$1,$1),
		       ('reddit','2','https://reddit.com/r/webdevelopers/comments/2','other','Unkey API',$1,'Unkey',$1,$1)`, e.now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query social.MentionQuery
		count social.Counts
	}{
		{social.MentionQuery{Subreddit: "r/WebDev"}, social.Counts{Total: 1}},
		{social.MentionQuery{Network: social.X, Author: "@Alex"}, social.Counts{Total: 1, Possible: 1, Hidden: 2}},
		{social.MentionQuery{Network: social.Reddit, Author: "u/alex"}, social.Counts{Total: 1}},
		{social.MentionQuery{Topic: "Gateway", Limit: 1}, social.Counts{Total: 2, Possible: 1, Hidden: 2}},
	} {
		if got := e.mentions(tc.query); got.Counts != tc.count {
			t.Errorf("preview %+v: got %+v, want %+v", tc.query, got.Counts, tc.count)
		}
	}
	before := e.mentions(social.MentionQuery{})
	preview := e.mentions(social.MentionQuery{Topic: "gateway"})
	if _, err := e.svc.AddFilter(e.ctx, social.FilterInput{Kind: social.Topic, Mode: social.LeaveOut, Value: "gateway"}); err != nil {
		t.Fatal(err)
	}
	after := e.mentions(social.MentionQuery{})
	if before.Total-after.Total != preview.Total || before.Possible-after.Possible != preview.Possible {
		t.Fatalf("unexpected impact: before %+v, preview %+v, after %+v", before.Counts, preview.Counts, after.Counts)
	}
}

func TestPausedHistoryAndRequiredTopics(t *testing.T) {
	e := unkey(t)
	post := e.post("one", "unkey gateway", 1)
	other := e.post("two", "unkey.com", 2)
	e.review(other, "keep")
	paused := e.put(social.SettingsInput{Enabled: new(false)})
	if paused.Enabled || !paused.HasPosts || paused.LastFetchAt != nil || paused.NextFetchAt != nil {
		t.Fatalf("posts stored without a completed search should remain available: %+v", paused)
	}
	rule, err := e.svc.AddFilter(e.ctx, social.FilterInput{Kind: social.Topic, Mode: social.Only, Value: "gateway"})
	if err != nil {
		t.Fatal(err)
	}
	list := e.mentions(social.MentionQuery{})
	if list.Total != 1 || list.Mentions[0].ID != post || list.Mentions[0].Reason != "Included topic" || list.Hidden != 1 || list.Possible != 0 {
		t.Fatalf("only rule should supply context and override a keep: %+v", list)
	}
	if err := e.svc.RemoveFilter(e.ctx, rule.ID); err != nil {
		t.Fatal(err)
	}
	list = e.mentions(social.MentionQuery{})
	if list.Total != 1 || list.Mentions[0].ID != other || list.Mentions[0].Decision != "keep" || list.Possible != 1 {
		t.Fatalf("past decisions should survive rule changes: %+v", list)
	}
}

func TestMentionsSince(t *testing.T) {
	e := newEnv(t, false)
	for _, tc := range []struct {
		zone, since, cutoff string
	}{
		{"America/New_York", "2026-11-01", "2026-11-01T04:00:00Z"},
		{"America/New_York", "2026-11-02", "2026-11-02T05:00:00Z"},
		{"America/New_York", "2026-11-03T01:00:00+02:00", "2026-11-02T23:00:00Z"},
		{"Invalid/Zone", "2026-11-04", "2026-11-04T00:00:00Z"},
	} {
		t.Run(tc.since, func(t *testing.T) {
			if _, err := e.db.Exec(e.ctx, "UPDATE instance_settings SET time_zone = $1", tc.zone); err != nil {
				t.Fatal(err)
			}
			cutoff, err := time.Parse(time.RFC3339, tc.cutoff)
			if err != nil {
				t.Fatal(err)
			}
			e.now = cutoff.Add(-time.Second)
			e.post("alex", "Northwind Cloud before "+tc.since, 0)
			e.now = cutoff
			id := e.post("alex", "Northwind Cloud at "+tc.since, 0)
			got, err := e.svc.Mentions(e.ctx, social.MentionQuery{Since: tc.since, Search: tc.since})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Mentions) != 1 || got.Mentions[0].ID != id {
				t.Fatalf("want only post at %s, got %+v", tc.cutoff, got.Mentions)
			}
		})
	}
}
