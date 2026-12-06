// Package crawlers finds the AI crawlers in a website's request logs:
// which AI product fetched which page, when, and why. Logs arrive in
// whatever shape the site's platform emits; only lines from a crawler in
// the registry are kept.
package crawlers

import (
	"regexp"
	"slices"
	"strings"
)

// Purpose is why a crawler fetches pages. It is stored in every row and
// sent as is, so a value never changes once released.
type Purpose string

const (
	// User is a page fetched live because a person asked the AI app
	// something.
	User Purpose = "user"
	// Search is a page fetched to build the index an AI app searches.
	Search Purpose = "search"
	// Training is a page collected to train models.
	Training Purpose = "training"
)

// Purposes in the order the page and the docs show them.
var Purposes = []Purpose{User, Search, Training}

type Crawler struct {
	// Key is stored in every hit, so it never changes once released.
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	Operator string  `json:"operator"`
	Product  string  `json:"product" jsonschema:"what a person knows the operator's AI app as"`
	Purpose  Purpose `json:"purpose" jsonschema:"user: fetched live for a person's question; search: builds an AI app's search index; training: collects pages to train models"`
	// Token is the user agent token the operator documents, matched
	// case-insensitively.
	Token string `json:"token"`
	Docs  string `json:"docs" jsonschema:"the operator's page that documents the token"`
}

// registry is every crawler Byname recognizes. Each token comes from the
// operator's page in Docs. Tokens that only appear in robots.txt, such as
// Google-Extended and Applebot-Extended, never reach a log, so they are
// not here.
var registry = []Crawler{
	{"chatgpt-user", "ChatGPT-User", "OpenAI", "ChatGPT", User, "ChatGPT-User", "https://developers.openai.com/api/docs/bots"},
	{"oai-searchbot", "OAI-SearchBot", "OpenAI", "ChatGPT", Search, "OAI-SearchBot", "https://developers.openai.com/api/docs/bots"},
	{"gptbot", "GPTBot", "OpenAI", "ChatGPT", Training, "GPTBot", "https://developers.openai.com/api/docs/bots"},

	{"claude-user", "Claude-User", "Anthropic", "Claude", User, "Claude-User", anthropicDocs},
	{"claude-searchbot", "Claude-SearchBot", "Anthropic", "Claude", Search, "Claude-SearchBot", anthropicDocs},
	{"claudebot", "ClaudeBot", "Anthropic", "Claude", Training, "ClaudeBot", anthropicDocs},

	{"perplexity-user", "Perplexity-User", "Perplexity", "Perplexity", User, "Perplexity-User", "https://docs.perplexity.ai/guides/bots"},
	{"perplexitybot", "PerplexityBot", "Perplexity", "Perplexity", Search, "PerplexityBot", "https://docs.perplexity.ai/guides/bots"},

	{"google-agent", "Google-Agent", "Google", "Google agents", User, "Google-Agent", googleUserDocs},
	{"google-gemininotebook", "Google-GeminiNotebook", "Google", "Gemini Notebook", User, "Google-GeminiNotebook", googleUserDocs},
	{"google-cloudvertexbot", "Google-CloudVertexBot", "Google", "Vertex AI Agents", Search, "Google-CloudVertexBot",
		"https://developers.google.com/crawling/docs/crawlers-fetchers/google-common-crawlers"},

	{"meta-externalfetcher", "meta-externalfetcher", "Meta", "Meta AI", User, "meta-externalfetcher", metaDocs},
	{"meta-webindexer", "meta-webindexer", "Meta", "Meta AI", Search, "meta-webindexer", metaDocs},
	{"meta-externalagent", "meta-externalagent", "Meta", "Meta AI", Training, "meta-externalagent", metaDocs},

	{"mistralai-user", "MistralAI-User", "Mistral AI", "Vibe", User, "MistralAI-User", "https://docs.mistral.ai/robots"},
	{"mistralai-index", "MistralAI-Index", "Mistral AI", "Vibe", Search, "MistralAI-Index", "https://docs.mistral.ai/robots"},
	{"mistralai-training", "MistralAI-Training", "Mistral AI", "Mistral models", Training, "MistralAI-Training", "https://docs.mistral.ai/robots"},

	{"amzn-user", "Amzn-User", "Amazon", "Alexa", User, "Amzn-User", "https://developer.amazon.com/amazonbot"},
	{"amzn-searchbot", "Amzn-SearchBot", "Amazon", "Amazon", Search, "Amzn-SearchBot", "https://developer.amazon.com/amazonbot"},
	{"amazonbot", "Amazonbot", "Amazon", "Amazon", Training, "Amazonbot", "https://developer.amazon.com/amazonbot"},

	{"applebot", "Applebot", "Apple", "Siri and Spotlight", Search, "Applebot", "https://support.apple.com/en-us/119829"},
	{"duckassistbot", "DuckAssistBot", "DuckDuckGo", "DuckAssist", Search, "DuckAssistBot", "https://duckduckgo.com/duckduckgo-help-pages/results/duckassistbot"},
	{"youbot", "YouBot", "You.com", "You.com", Search, "YouBot", "https://you.com/docs/youbot"},
	{"ccbot", "CCBot", "Common Crawl", "Common Crawl", Training, "CCBot", "https://commoncrawl.org/ccbot"},
}

const (
	anthropicDocs  = "https://support.claude.com/en/articles/8896518-does-anthropic-crawl-data-from-the-web-and-how-can-site-owners-block-the-claudebot-crawler"
	googleUserDocs = "https://developers.google.com/search/docs/crawling-indexing/google-user-triggered-fetchers"
	metaDocs       = "https://developers.facebook.com/docs/sharing/webmasters/web-crawlers"
)

// Registry is every crawler, in the order the page and the docs list them.
func Registry() []Crawler { return slices.Clone(registry) }

// byLength is the registry, longest token first, so a token that contains
// another wins over it.
var byLength = func() []Crawler {
	c := slices.Clone(registry)
	slices.SortStableFunc(c, func(a, b Crawler) int { return len(b.Token) - len(a.Token) })
	return c
}()

var byKey = func() map[string]Crawler {
	m := map[string]Crawler{}
	for _, c := range registry {
		m[c.Key] = c
	}
	return m
}()

// Lookup is the crawler with key.
func Lookup(key string) (Crawler, bool) {
	c, ok := byKey[key]
	return c, ok
}

// Identify is the crawler whose token userAgent carries as a whole word:
// GPTBot/1.1 is GPTBot, but XGPTBot and GPTBot-Extended are neither.
func Identify(userAgent string) (Crawler, bool) {
	ua := strings.ToLower(userAgent)
	for _, c := range byLength {
		tok := strings.ToLower(c.Token)
		for from := 0; ; {
			i := strings.Index(ua[from:], tok)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(tok)
			if (start == 0 || !wordByte(ua[start-1])) && (end == len(ua) || !wordByte(ua[end])) {
				return c, true
			}
			from = start + 1
		}
	}
	return Crawler{}, false
}

func wordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '-' || b == '_'
}

// MatchPattern is a regular expression that matches every registry token,
// for a snippet that sends only likely-AI requests. It is plain
// alternation, so JavaScript, Go, VRL and PCRE all read it the same way;
// the caller makes it case-insensitive. It may match more than Identify
// does, never less.
func MatchPattern() string {
	toks := make([]string, len(byLength))
	for i, c := range byLength {
		toks[i] = regexp.QuoteMeta(c.Token)
	}
	return strings.Join(toks, "|")
}
