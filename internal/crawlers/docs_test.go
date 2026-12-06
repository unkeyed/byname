package crawlers

import (
	"os"
	"regexp"
	"testing"
)

// A crawler table row: key, token, operator, product, purpose and the docs link.
var docRow = regexp.MustCompile("(?m)^\\| `([a-z0-9-]+)` \\| `([^`]+)` \\| ([^|]+) \\| ([^|]+) \\| `([a-z]+)` \\| \\[[^\\]]+\\]\\(([^)]+)\\) \\|$")

func TestDocsListEveryCrawler(t *testing.T) {
	doc, err := os.ReadFile("../../docs/crawlers.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]Crawler{}
	for _, m := range docRow.FindAllStringSubmatch(string(doc), -1) {
		rows[m[1]] = Crawler{Key: m[1], Token: m[2], Operator: m[3], Product: m[4], Purpose: Purpose(m[5]), Docs: m[6]}
	}
	for _, c := range Registry() {
		row, ok := rows[c.Key]
		if !ok {
			t.Errorf("docs/crawlers.md does not list %s; add a row to its crawler table", c.Key)
			continue
		}
		want := Crawler{Key: c.Key, Token: c.Token, Operator: c.Operator, Product: c.Product, Purpose: c.Purpose, Docs: c.Docs}
		if row != want {
			t.Errorf("docs/crawlers.md row for %s is %+v, the registry says %+v", c.Key, row, want)
		}
		delete(rows, c.Key)
	}
	for key := range rows {
		t.Errorf("docs/crawlers.md lists %s, which the registry does not know", key)
	}
}
