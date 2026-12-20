package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/unkeyed/byname/internal/app"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/social"
)

type leftOutList struct {
	Accounts []social.LeftOut `json:"accounts"`
}

type filterList struct {
	Filters []social.Filter `json:"filters"`
}

// addSocialTools registers the social mentions tools.
func addSocialTools(srv *mcp.Server, svc app.Services) {
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "list_social_mentions", Annotations: readOnly(),
		Description: "List relevant social mentions with evidence, author, text, engagement and link. Preview the impact of a filter with an exact topic, subreddit or author and network. Search by text or set status to possible for name-only results or hidden for dismissed and excluded posts. GET /v1/social/mentions."},
		func(ctx context.Context, _ core.Actor, in social.MentionQuery) (social.MentionList, error) {
			return svc.Social.Mentions(ctx, in)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "preview_social_matching", Annotations: readOnly(),
		Description: "Preview counts and examples of saved posts that would move with a proposed matching mode and topic list. Makes no changes or paid calls. POST /v1/social/matching/preview."},
		func(ctx context.Context, _ core.Actor, in social.MatchingInput) (social.MatchingPreview, error) {
			return svc.Social.PreviewMatching(ctx, in)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "update_social_matching", Annotations: mutates(false, true),
		Description: "Set the matching mode and topics for past and future posts, leaving the paid searches unchanged. Read get_social_settings first. PUT /v1/social/matching."},
		func(ctx context.Context, _ core.Actor, in social.MatchingInput) (social.Matching, error) {
			return svc.Social.PutMatching(ctx, in)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "review_social_mentions", Annotations: mutates(false, true),
		Description: "Keep or hide individual posts for the team, or restore automatic matching. Exclusions still apply. Use IDs from list_social_mentions. PUT /v1/social/mentions/review."},
		func(ctx context.Context, _ core.Actor, in social.ReviewInput) (social.ReviewResult, error) {
			return svc.Social.ReviewMentions(ctx, in)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "get_social_digest", Annotations: readOnly(),
		Description: "One day's or week's social mentions grouped by network with the most engaged first, the authors new in it, and what the searches cost, without left-out accounts or filtered-out posts; the latest period that has ended unless day names one. GET /v1/social/digest."},
		func(ctx context.Context, _ core.Actor, in social.DigestQuery) (social.Digest, error) {
			return svc.Social.Digest(ctx, in)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "get_social_settings", Annotations: readOnly(),
		Description: "Read the brand signals, matching mode, suggested and added topics, search terms, network status, search schedule and digest cadence. GET /v1/social/settings."},
		func(ctx context.Context, _ core.Actor, _ noInput) (social.Settings, error) {
			return svc.Social.Settings(ctx)
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "list_left_out_accounts", Annotations: readOnly(),
		Description: "The accounts whose mentions are hidden, such as teammates and the company's own accounts, each with its label and how many stored mentions it hides. GET /v1/social/left-out."},
		func(ctx context.Context, _ core.Actor, _ noInput) (leftOutList, error) {
			v, err := svc.Social.LeftOutAccounts(ctx)
			return leftOutList{v}, err
		})
	addTool(srv, core.ResultsRead, &mcp.Tool{Name: "list_social_filters", Annotations: readOnly(),
		Description: "The topics and subreddits that social mentions are filtered by: each one left out (its posts are hidden) or kept to (only posts matching one are shown), with how many stored mentions it matches. GET /v1/social/filters."},
		func(ctx context.Context, _ core.Actor, _ noInput) (filterList, error) {
			v, err := svc.Social.Filters(ctx)
			return filterList{v}, err
		})

	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "update_social_settings", Annotations: mutates(false, true),
		Description: "Turn social searches on or off (enabled; omit it to keep the setting), replace the search terms, the fetch period and the digest schedule, and turn networks on or off (read them with get_social_settings first). Treg networks cost money per search and nothing runs before onboarding is finished. PUT /v1/social/settings."},
		func(ctx context.Context, _ core.Actor, in social.SettingsInput) (social.Settings, error) {
			return svc.Social.PutSettings(ctx, in)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "leave_out_account", Annotations: mutates(false, true),
		Description: "Leave an account out of social mentions, or relabel one already left out; its past mentions are hidden too. POST /v1/social/left-out."},
		func(ctx context.Context, _ core.Actor, in social.LeftOutInput) (social.LeftOut, error) {
			return svc.Social.LeaveOut(ctx, in)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "remove_left_out_account", Annotations: mutates(true, true),
		Description: "Take an account off the left-out list, so its mentions show again. DELETE /v1/social/left-out/{id}."},
		func(ctx context.Context, _ core.Actor, in byID) (deleted, error) {
			return deleted{in.ID}, svc.Social.RemoveLeftOut(ctx, in.ID)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "add_social_filter", Annotations: mutates(false, true),
		Description: "Leave a topic or subreddit out of social mentions (mode leave_out), or show only the posts that match it (mode only), such as leaving out the topic weather when the brand's name means something else there; it applies to past mentions too, and setting one already set changes its mode. POST /v1/social/filters."},
		func(ctx context.Context, _ core.Actor, in social.FilterInput) (social.Filter, error) {
			return svc.Social.AddFilter(ctx, in)
		})
	addTool(srv, core.ConfigWrite, &mcp.Tool{Name: "remove_social_filter", Annotations: mutates(true, true),
		Description: "Take a topic or subreddit filter off, so the posts it hid show again. DELETE /v1/social/filters/{id}."},
		func(ctx context.Context, _ core.Actor, in byID) (deleted, error) {
			return deleted{in.ID}, svc.Social.RemoveFilter(ctx, in.ID)
		})
}
