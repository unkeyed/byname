package crawlers

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestRegistryKeysAndTokensAreUnique(t *testing.T) {
	keys, tokens := map[string]bool{}, map[string]bool{}
	for _, c := range registry {
		if c.Key != strings.ToLower(c.Key) || c.Key == "" {
			t.Errorf("key %q is not lowercase", c.Key)
		}
		if keys[c.Key] {
			t.Errorf("two crawlers have key %q", c.Key)
		}
		keys[c.Key] = true
		tok := strings.ToLower(c.Token)
		if tokens[tok] {
			t.Errorf("two crawlers have token %q", c.Token)
		}
		tokens[tok] = true
		if !slices.Contains(Purposes, c.Purpose) {
			t.Errorf("%s has purpose %q, not one of %v", c.Key, c.Purpose, Purposes)
		}
		if !strings.HasPrefix(c.Docs, "https://") || c.Name == "" || c.Operator == "" || c.Product == "" {
			t.Errorf("%s needs a name, operator, product and its operator's https docs page", c.Key)
		}
	}
}

// The user agents are the ones the operators' pages give, or the token in
// a browser-like string where a page gives only the token.
func TestIdentify(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; GPTBot/1.1; +https://openai.com/gptbot":                      "gptbot",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot":                   "chatgpt-user",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; OAI-SearchBot/1.0; +https://openai.com/searchbot)":            "oai-searchbot",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)":                     "claudebot",
		"Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)":                                                       "claude-user",
		"Mozilla/5.0 (compatible; Claude-SearchBot/1.0; +https://www.anthropic.com)":                                                  "claude-searchbot",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; PerplexityBot/1.0; +https://perplexity.ai/perplexitybot)":     "perplexitybot",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; Perplexity-User/1.0; +https://perplexity.ai/perplexity-user)": "perplexity-user",
		"meta-externalagent/1.1 (+https://developers.facebook.com/docs/sharing/webmasters/crawler)":                                   "meta-externalagent",
		"meta-externalfetcher/1.1": "meta-externalfetcher",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; Amazonbot/0.1; +https://developer.amazon.com/support/amazonbot) Chrome/119":                               "amazonbot",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)": "applebot",
		"CCBot/2.0 (https://commoncrawl.org/faq/)":                       "ccbot",
		"DuckAssistBot/1.2; (+http://duckduckgo.com/duckassistbot.html)": "duckassistbot",
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/W.X.Y.Z Mobile Safari/537.36 (compatible; Google-Agent; +https://developers.google.com/crawling/docs/crawlers-fetchers/google-agent)": "google-agent",
		"mozilla/5.0 (compatible; mistralai-user/1.0; +https://docs.mistral.ai/robots)": "mistralai-user",
	} {
		c, ok := Identify(ua)
		if !ok || c.Key != want {
			t.Errorf("Identify(%q) = %q, %v; want %q", ua, c.Key, ok, want)
		}
	}
}

func TestIdentifyNeedsTheWholeToken(t *testing.T) {
	for _, ua := range []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36",
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"XGPTBot/1.0",
		"Applebot-Extended/1.0",
		"my-ccbot-clone",
		"",
	} {
		if c, ok := Identify(ua); ok {
			t.Errorf("Identify(%q) = %s; want no crawler", ua, c.Key)
		}
	}
}

// Every token must find itself, not a crawler whose token it contains or
// that contains it.
func TestIdentifyPicksTheSpecificToken(t *testing.T) {
	for _, c := range registry {
		got, ok := Identify("Mozilla/5.0 (compatible; " + c.Token + "/1.0)")
		if !ok || got.Key != c.Key {
			t.Errorf("Identify(%s) = %q; want %q", c.Token, got.Key, c.Key)
		}
	}
}

// The snippets' pre-filter must let through everything Identify accepts.
func TestMatchPatternMatchesEveryToken(t *testing.T) {
	re := regexp.MustCompile("(?i)" + MatchPattern())
	for _, c := range registry {
		if !re.MatchString("Mozilla/5.0 (compatible; " + strings.ToUpper(c.Token) + "/1.0)") {
			t.Errorf("MatchPattern misses %s", c.Token)
		}
	}
	if re.MatchString("Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/131.0 Safari/537.36") {
		t.Error("MatchPattern matches a browser")
	}
}
