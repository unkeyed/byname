package engines

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// PageExtract reads one web page's text. Treg routes it to a provider that
// can read the page.
var PageExtract = Tool{ID: "treg.web.extract", MaxCostUSD: 0.01}

// Extract reads the page at url through Treg and returns its text, as
// markdown where the provider gives it. A page no provider could read is a
// StatusFailed Result, with what Treg charged for trying. An error means
// there is no answer: the connection failed (retry with the same
// idempotencyKey), or Treg refused the call (*Refusal). Treg may answer from
// its cache.
func (t Treg) Extract(ctx context.Context, url, idempotencyKey string) (Result, error) {
	resp, body, err := t.do(ctx, http.MethodPost, PageExtract.ID, providerRequest{Body: map[string]string{"url": url}},
		callOptions{IdempotencyKey: idempotencyKey, MaxCostUSD: PageExtract.MaxCostUSD})
	if err != nil {
		return Result{}, err
	}
	var res Result
	if resp.StatusCode/100 == 2 {
		res = parseExtract(body)
	} else {
		res = failed("provider HTTP %d", resp.StatusCode)
	}
	res.Raw = body
	res.CostUSD = chargedUSD(resp.Header)
	res.CallID = resp.Header.Get("X-Treg-Call-Id")
	return res, nil
}

func parseExtract(raw []byte) Result {
	var b struct {
		Output struct {
			Pages []json.RawMessage `json:"pages"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return failed("the answer did not parse: %v", err)
	}
	var texts []string
	for _, p := range b.Output.Pages {
		if text := pageText(p); text != "" {
			texts = append(texts, text)
		}
	}
	if len(texts) == 0 {
		return failed("no text found on the page")
	}
	return Result{Status: StatusOK, Text: strings.Join(texts, "\n\n")}
}

// pageFields are where providers put a page's text, the fullest first.
var pageFields = []string{"markdown", "markdown_content", "full_content", "content", "text", "html", "excerpts", "highlights"}

// pageText is the text of one page as its provider gave it: the page itself
// as text, or an object with the text in one of pageFields.
func pageText(raw json.RawMessage) string {
	if text := textOf(raw); text != "" {
		return text
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ""
	}
	for _, name := range pageFields {
		if text := textOf(fields[name]); text != "" {
			return text
		}
	}
	return ""
}

// textOf reads a text, a list of texts, or an object with its text in data,
// as Context.dev gives markdown. Anything else is "".
func textOf(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return strings.TrimSpace(strings.Join(list, "\n\n"))
	}
	var object struct {
		Data string `json:"data"`
	}
	_ = json.Unmarshal(raw, &object)
	return strings.TrimSpace(object.Data)
}
