package httpapi

import (
	"context"
	"fmt"
	"github.com/unkeyed/byname/internal/social/socialtest"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/checks/checkstest"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/social"
)

// socialFixtures is the body the fake Treg answers each social tool with,
// from internal/social/testdata.
var socialFixtures = map[string]string{
	"anyapi.x.search.posts":              "anyapi.x.search.posts.json",
	"crawl4ai.reddit.search.posts":       "crawl4ai.reddit.search.posts.json",
	"crawl4ai.hackernews.search.stories": "crawl4ai.hackernews.search.stories.json",
	"anyapi.linkedin.search.posts":       "anyapi.linkedin.search.posts.json",
	"crawl4ai.youtube.search.videos":     "crawl4ai.youtube.search.videos.json",
	"tikhub.x.threads-web-search-recent": "tikhub.x.threads-web-search-recent.synthetic.json",
}

// fakeBluesky serves the recorded Bluesky search answer, so no test calls
// the real Bluesky.
func fakeBluesky(t *testing.T) string {
	body := socialtest.Naming(t, socialtest.Fixture(t, "bluesky.searchPosts.json"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

// seedMentions sets the brand up as Northwind and stores the fixtures' 14
// posts, two per network.
func seedMentions(t *testing.T, c client) {
	t.Helper()
	ctx := context.Background()
	for tool, file := range socialFixtures {
		c.treg.SetBody(tool, socialtest.Naming(t, socialtest.Fixture(t, file)))
	}
	if _, err := c.svc.Config.PutSettings(ctx, checkstest.Settings()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.Config.SetCredential(ctx, "treg", "treg_test_token", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(ctx, `UPDATE instance_settings SET onboarded_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.Social.PutSettings(ctx, social.SettingsInput{Enabled: new(true), FetchEveryHours: 6, DigestCadence: social.Weekly, DigestWeekday: 1}); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.Social.Fetch(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestMentionSortingAndPagingOverHTTP(t *testing.T) {
	c := newServer(t)
	person, _ := login(t, c)
	reader := c.withKey(t, person, core.ResultsRead)
	seedMentions(t, c)

	var sorted, page social.MentionList
	reader.call("GET", "/v1/social/mentions?sort=engagement", nil, http.StatusOK, &sorted)
	if len(sorted.Mentions) != 14 || sorted.Total != 14 {
		t.Fatalf("sorted mentions = %d of %d, want 14", len(sorted.Mentions), sorted.Total)
	}
	for i := 1; i < len(sorted.Mentions); i++ {
		if sorted.Mentions[i].Engagement.Total > sorted.Mentions[i-1].Engagement.Total {
			t.Fatalf("mentions are not in descending engagement order at index %d", i)
		}
	}
	reader.call("GET", "/v1/social/mentions?sort=engagement&limit=2&offset=2", nil, http.StatusOK, &page)
	if len(page.Mentions) != 2 || page.Total != sorted.Total || page.Mentions[0].ID != sorted.Mentions[2].ID || page.Mentions[1].ID != sorted.Mentions[3].ID {
		t.Fatalf("second page = %+v, want items 3 and 4 from the full sorted list", page)
	}
	reader.call("GET", "/v1/social/mentions?offset=-1", nil, http.StatusBadRequest, nil)
	reader.call("GET", "/v1/social/mentions?sort=unknown", nil, http.StatusBadRequest, nil)
}

func TestSocialOverHTTP(t *testing.T) {
	c := newServer(t)
	person, agent := login(t, c)
	reader := c.withKey(t, person, core.ResultsRead)
	seedMentions(t, c)

	var list struct {
		Mentions []struct {
			Network      string `json:"network"`
			AuthorHandle string `json:"author_handle"`
			Hidden       bool   `json:"hidden"`
		} `json:"mentions"`
		Total  int `json:"total"`
		Hidden int `json:"hidden"`
	}
	reader.call("GET", "/v1/social/mentions", nil, http.StatusOK, &list)
	if list.Total != 14 || list.Hidden != 0 || len(list.Mentions) != 14 {
		t.Fatalf("mentions = total %d hidden %d listed %d, want 14, 0, 14", list.Total, list.Hidden, len(list.Mentions))
	}
	reader.call("GET", "/v1/social/mentions?network=mastodon", nil, http.StatusBadRequest, nil)
	reader.call("GET", "/v1/social/settings", nil, http.StatusOK, nil)
	reader.call("GET", "/v1/social/left-out", nil, http.StatusOK, nil)
	reader.call("GET", "/v1/social/digest?day=2026-11-18", nil, http.StatusOK, nil)

	leave := map[string]string{"network": "threads", "handle": "https://www.threads.com/@Northwind.Cloud", "label": "Our accounts"}
	settings := map[string]any{"terms": []string{"Northwind Cloud"}, "fetch_every_hours": 12, "digest_cadence": "daily", "digest_weekday": 1}
	reader.call("POST", "/v1/social/left-out", leave, http.StatusForbidden, nil)
	reader.call("PUT", "/v1/social/settings", settings, http.StatusForbidden, nil)

	var left struct {
		ID       int64  `json:"id"`
		Handle   string `json:"handle"`
		Mentions int    `json:"mentions"`
	}
	agent.call("POST", "/v1/social/left-out", leave, http.StatusOK, &left)
	if left.Handle != "northwind.cloud" || left.Mentions != 1 {
		t.Fatalf("left out = %+v, want northwind.cloud hiding 1 mention", left)
	}
	reader.call("GET", "/v1/social/mentions?include_hidden=true&network=threads", nil, http.StatusOK, &list)
	if list.Total != 1 || list.Hidden != 1 || len(list.Mentions) != 2 {
		t.Fatalf("threads with hidden = %+v, want 1 shown, 1 hidden, both listed", list)
	}
	reader.call("DELETE", fmt.Sprintf("/v1/social/left-out/%d", left.ID), nil, http.StatusForbidden, nil)
	agent.call("DELETE", fmt.Sprintf("/v1/social/left-out/%d", left.ID), nil, http.StatusNoContent, nil)
	agent.call("DELETE", fmt.Sprintf("/v1/social/left-out/%d", left.ID), nil, http.StatusNotFound, nil)

	topic := map[string]string{"kind": "subreddit", "mode": "leave_out", "value": "r/rust"}
	reader.call("POST", "/v1/social/filters", topic, http.StatusForbidden, nil)
	agent.call("POST", "/v1/social/filters", map[string]string{"kind": "subreddit", "mode": "leave_out", "value": "r/"}, http.StatusBadRequest, nil)
	var filter struct {
		ID       int64  `json:"id"`
		Value    string `json:"value"`
		Mentions int    `json:"mentions"`
	}
	agent.call("POST", "/v1/social/filters", topic, http.StatusOK, &filter)
	if filter.Value != "rust" || filter.Mentions != 1 {
		t.Fatalf("filter = %+v, want r/rust matching 1 mention", filter)
	}
	reader.call("GET", "/v1/social/filters", nil, http.StatusOK, nil)
	reader.call("GET", "/v1/social/mentions", nil, http.StatusOK, &list)
	if list.Total != 13 || list.Hidden != 1 {
		t.Fatalf("with r/rust left out: total %d hidden %d, want 13 and 1", list.Total, list.Hidden)
	}
	reader.call("DELETE", fmt.Sprintf("/v1/social/filters/%d", filter.ID), nil, http.StatusForbidden, nil)
	agent.call("DELETE", fmt.Sprintf("/v1/social/filters/%d", filter.ID), nil, http.StatusNoContent, nil)

	var st struct {
		Enabled         bool   `json:"enabled"`
		FetchEveryHours int    `json:"fetch_every_hours"`
		DigestCadence   string `json:"digest_cadence"`
		Networks        []struct {
			Network string `json:"network"`
		} `json:"networks"`
	}
	agent.call("PUT", "/v1/social/settings", settings, http.StatusOK, &st)
	if !st.Enabled || st.FetchEveryHours != 12 || st.DigestCadence != "daily" || len(st.Networks) != 7 {
		t.Fatalf("settings = %+v, want social still on: leaving enabled out keeps it", st)
	}
	settings["enabled"] = false
	agent.call("PUT", "/v1/social/settings", settings, http.StatusOK, &st)
	if st.Enabled {
		t.Fatal("enabled false left social on")
	}
	agent.call("PUT", "/v1/social/settings", map[string]any{"terms": []string{}, "fetch_every_hours": 5, "digest_cadence": "daily", "digest_weekday": 1}, http.StatusBadRequest, nil)
}

// TestSocialToolsOverMCP calls each social read tool over a real OAuth
// connection, which validates every output against its schema.
func TestSocialToolsOverMCP(t *testing.T) {
	anon, person := newLocalServer(t)
	seedMentions(t, anon)
	_, tok := connect(t, anon, person, "social reader")
	cs, err := mcpSession(anon, tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for name, args := range map[string]map[string]any{
		"list_social_mentions": {"network": "bluesky", "include_hidden": true}, "get_social_digest": {"day": "2026-11-18"},
		"get_social_settings": nil, "list_left_out_accounts": nil,
		"preview_social_matching": {"mode": "custom", "topics": []string{"invoicing"}},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Errorf("%s: %v %+v", name, err, res)
			continue
		}
		if b, _ := res.StructuredContent.(map[string]any); name == "list_social_mentions" && b["total"] != float64(2) {
			t.Errorf("list_social_mentions = %v, want the two Bluesky posts", res.StructuredContent)
		}
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "leave_out_account", Arguments: map[string]any{"network": "x", "handle": "@someone", "label": "Team"}})
	if err != nil || !res.IsError {
		t.Fatalf("leave_out_account over a results:read connection: %v %+v, want a tool error", err, res)
	}
}

func TestSocialMatchingAndReviewOverHTTP(t *testing.T) {
	c := newServer(t)
	person, agent := login(t, c)
	reader := c.withKey(t, person, core.ResultsRead)
	seedMentions(t, c)
	if _, err := c.db.Exec(context.Background(), `INSERT INTO social_mention
		(network,post_id,url,author_handle,text,posted_at,term,first_seen_at,last_seen_at)
		VALUES ('x','extra','','ada','northwind blew through town',now(),'Northwind',now(),now())`); err != nil {
		t.Fatal(err)
	}
	var page social.MentionList
	reader.call("GET", "/v1/social/mentions?status=possible&search=ADO", nil, 200, &page)
	if len(page.Mentions) != 0 {
		t.Fatal(page)
	}
	reader.call("GET", "/v1/social/mentions?status=possible&search=TOWN", nil, 200, &page)
	if len(page.Mentions) != 1 || page.Total != 0 || page.Possible != 1 || page.Mentions[0].Status != "possible" || page.Mentions[0].Decision != "auto" {
		t.Fatalf("possible posts: %+v", page)
	}
	id := page.Mentions[0].ID
	reader.call("GET", "/v1/social/mentions?network=x&author=%40Ada&topic=TOWN&status=possible", nil, 200, &page)
	if page.Possible != 1 || len(page.Mentions) != 1 || page.Mentions[0].ID != id {
		t.Fatalf("exact account and topic: %+v", page)
	}
	reader.call("GET", "/v1/social/mentions?topic=own&status=possible", nil, 200, &page)
	if page.Possible != 0 {
		t.Fatal("topic preview matched part of a word")
	}
	reader.call("GET", "/v1/social/mentions?author=ada", nil, 400, nil)
	reader.call("GET", "/v1/social/mentions?subreddit=!", nil, 400, nil)
	reader.call("GET", "/v1/social/mentions?topic=a", nil, 400, nil)
	draft := social.MatchingInput{Mode: "custom", Topics: []string{"town"}}
	review := social.ReviewInput{Reviews: []social.Review{{ID: id, Decision: "hide"}}}
	reader.call("PUT", "/v1/social/matching", draft, 403, nil)
	reader.call("PUT", "/v1/social/mentions/review", review, 403, nil)
	var preview social.MatchingPreview
	reader.call("POST", "/v1/social/matching/preview", draft, 200, &preview)
	if preview.Total != 15 || preview.Possible != 0 || preview.Added != 1 || len(preview.Examples) != 1 || preview.Examples[0].ID != id {
		t.Fatalf("preview: %+v", preview)
	}
	reader.call("GET", "/v1/social/mentions", nil, 200, &page)
	if page.Total != 14 || page.Possible != 1 {
		t.Fatal("preview changed what people see")
	}
	var saved social.Matching
	agent.call("PUT", "/v1/social/matching", draft, 200, &saved)
	if saved.Mode != "custom" || len(saved.Topics) != 1 || saved.Topics[0] != "town" {
		t.Fatalf("saved matching: %+v", saved)
	}
	reader.call("GET", "/v1/social/mentions?status=relevant&search=town", nil, 200, &page)
	if page.Total != 1 || len(page.Mentions) != 1 || page.Mentions[0].Reason != "Topic · town" {
		t.Fatalf("saved match: %+v", page)
	}
	agent.call("PUT", "/v1/social/mentions/review", review, 200, nil)
	reader.call("GET", "/v1/social/mentions?status=hidden", nil, 200, &page)
	if len(page.Mentions) != 1 || page.Mentions[0].ID != id || page.Mentions[0].Decision != "hide" || page.Possible != 0 {
		t.Fatalf("hidden: %+v", page)
	}
	reader.call("GET", "/v1/social/mentions?status=unknown", nil, 400, nil)
	reader.call("GET", "/v1/social/mentions?search="+strings.Repeat("a", 201), nil, 400, nil)
	agent.call("PUT", "/v1/social/matching", social.MatchingInput{Mode: "bad"}, 400, nil)
	agent.call("PUT", "/v1/social/matching", social.MatchingInput{Mode: "custom", Topics: []string{"x"}}, 400, nil)
	for _, rs := range [][]social.Review{
		{}, {{ID: id, Decision: "delete"}}, {{ID: -1, Decision: "keep"}},
		{{ID: id, Decision: "hide"}, {ID: id, Decision: "keep"}},
	} {
		agent.call("PUT", "/v1/social/mentions/review", social.ReviewInput{Reviews: rs}, 400, nil)
	}
	agent.call("PUT", "/v1/social/mentions/review", social.ReviewInput{Reviews: []social.Review{{ID: 99999, Decision: "hide"}}}, 404, nil)
}

func TestSocialReviewOverMCP(t *testing.T) {
	anon, person := newLocalServer(t)
	seedMentions(t, anon)
	id := register(t, anon, "social editor", loopbackRedirect)
	p := authorizeQuery(anon, id, loopbackRedirect)
	got := decide(t, person, consentHandle(t, anon, "/oauth/authorize?"+p.query.Encode()), true, core.ResultsRead, core.ConfigWrite)
	tok, _ := tokenRequest(t, anon, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {id}, "code": {got.Get("code")},
		"redirect_uri": {loopbackRedirect}, "code_verifier": {p.verifier},
	}, http.StatusOK)
	cs, err := mcpSession(anon, tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(name string, args any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", name, err, res)
		}
		return res.StructuredContent.(map[string]any)
	}
	if got := call("update_social_matching", social.MatchingInput{Mode: "custom", Topics: []string{"invoices"}}); got["mode"] != "custom" {
		t.Fatal(got)
	}
	post := call("list_social_mentions", map[string]any{"limit": 1})["mentions"].([]any)[0].(map[string]any)
	call("review_social_mentions", map[string]any{"reviews": []any{map[string]any{"id": post["id"], "decision": "hide"}}})
	if got := call("list_social_mentions", map[string]any{"status": "hidden"}); got["hidden"] != float64(1) || got["total"] != float64(13) {
		t.Fatal(got)
	}
}
