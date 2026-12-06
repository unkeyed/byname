package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/app"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/crawlers"
)

type crawlerSummaryInput struct {
	Days int `json:"days,omitempty" jsonschema:"whole days in the instance's time zone, today included, 1 to 90; 28 when 0"`
}

func addCrawlerTools(srv *mcp.Server, svc app.Services) {
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "ai_crawler_summary", Annotations: readOnly(),
		Description: "Which AI crawlers fetched the entity's website over the last days, from the request logs its platform sends: whether logs arrive (lines received, last received, never the ingest token), hits by purpose (user: fetched live for a person's question; search: builds an AI app's index; training: collects pages for models) with the period before for a trend, each crawler's hits, pages and last visit, hits per day by purpose, the 20 most fetched pages and which crawlers fetched them, and every crawler Byname recognizes. Identified by user agent only. GET /v1/crawlers/summary."},
		func(ctx context.Context, _ core.Actor, in crawlerSummaryInput) (crawlers.Summary, error) {
			return svc.Crawlers.Summary(ctx, in.Days)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "list_ai_crawler_hits", Annotations: readOnly(),
		Description: "The stored AI crawler requests to the entity's website, newest first: time, crawler key, host, path without its query string, status, client address and user agent, optionally for one crawler or one exact path, a page at a time. GET /v1/crawlers/hits."},
		func(ctx context.Context, _ core.Actor, in crawlers.HitFilter) (crawlers.HitPage, error) {
			return svc.Crawlers.Hits(ctx, in)
		})
}
