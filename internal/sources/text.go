package sources

import (
	"html"
	"regexp"
	"strings"
)

var (
	hiddenBlocks = regexp.MustCompile(`(?is)<!--.*?-->|<(script|style|noscript|template|svg)\b.*?</(script|style|noscript|template|svg)\s*>`)
	tags         = regexp.MustCompile(`(?s)<[^>]*>`)
	spaces       = regexp.MustCompile(`\s+`)
)

// htmlText is the text a reader sees in the HTML as served: tags, scripts
// and styles dropped and entities decoded. A page built in the browser can
// read as empty, which the UI says.
func htmlText(body string) string {
	s := hiddenBlocks.ReplaceAllString(body, " ")
	s = tags.ReplaceAllString(s, " ")
	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(s), " "))
}

// The parts of a markdown link or image. A label may hold one pair of
// brackets and a target one pair of parentheses, as Wikipedia's URLs do.
const (
	mdLabel  = `\[((?:[^\[\]\\]|\\.|\[[^\[\]]*\])*)\]`
	mdTarget = `\(\s*(?:<[^<>\n]*>|(?:[^\s()\\]|\\.|\([^\s()]*\))*)(?:\s+(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\([^()]*\)))?\s*\)`
)

var (
	mdImage = regexp.MustCompile(`!` + mdLabel + `(?:` + mdTarget + `|\[[^\[\]]*\])`)
	mdLink  = regexp.MustCompile(mdLabel + `(?:` + mdTarget + `|\[[^\[\]]*\])`)
	// A link defined apart from its words, on a line of its own. A footnote
	// ([^1]: text) is not one.
	mdDefinition = regexp.MustCompile(`(?m)^ {0,3}\[[^\[\]^][^\[\]]*\]:[ \t]*\S+[ \t]*(?:["'(].*)?$`)
	// An underscore counts as part of a word when brands are matched, so
	// _Northwind_ in italics would not name Northwind.
	mdOpenItalic  = regexp.MustCompile(`(^|[^\pL\pN_])_+`)
	mdCloseItalic = regexp.MustCompile(`_+($|[^\pL\pN_])`)
)

// markdownText is the text a reader sees in markdown: a link's words and not
// where it leads, no images, and no HTML tags among it. A brand named only
// in an address does not count, as in an HTML page.
func markdownText(body string) string {
	s := mdImage.ReplaceAllString(body, " ")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdDefinition.ReplaceAllString(s, " ")
	s = mdOpenItalic.ReplaceAllString(s, "$1")
	s = mdCloseItalic.ReplaceAllString(s, "$1")
	return htmlText(s)
}
