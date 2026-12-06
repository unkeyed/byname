package mcpserver

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

var (
	toolCountLine   = regexp.MustCompile(`Byname's MCP server has (\d+) tools\.`)
	toolTableRow    = regexp.MustCompile("(?m)^\\| `([a-z0-9_]+)` \\| `([^`]+)` \\| `([^`]+)` \\|")
	destructiveLine = regexp.MustCompile("Read tools are marked read-only, and ([^.]+) are marked destructive")
	backtickName    = regexp.MustCompile("`([a-z0-9_]+)`")
)

// TestDocsAgentsMatchesTools fails when docs/agents.md disagrees with the
// registered MCP tools: their count, table rows, scopes, or destructive list.
func TestDocsAgentsMatchesTools(t *testing.T) {
	raw, err := os.ReadFile("../../docs/agents.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	tools := listTools(t)

	m := toolCountLine.FindStringSubmatch(doc)
	if m == nil {
		t.Fatal("docs/agents.md is missing the MCP tool count sentence")
	}
	stated, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if stated != len(tools) {
		t.Errorf("docs/agents.md says Byname's MCP server has %d tools, but %d are registered; update the count in docs/agents.md", stated, len(tools))
	}

	docScopes := map[string]string{}
	for _, row := range toolTableRow.FindAllStringSubmatch(doc, -1) {
		name, scope := row[1], row[2]
		if _, dup := docScopes[name]; dup {
			t.Errorf("docs/agents.md lists tool %q more than once", name)
		}
		docScopes[name] = scope
	}

	registered := map[string]string{}
	var wantDestructive []string
	for _, tool := range tools {
		scope, _ := tool.Meta[ScopeMeta].(string)
		registered[tool.Name] = scope
		if tool.Annotations != nil && tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint {
			wantDestructive = append(wantDestructive, tool.Name)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(registered)) {
		got, ok := docScopes[name]
		switch {
		case !ok:
			t.Errorf("docs/agents.md does not list MCP tool %q; add it to the MCP tools table", name)
		case got != registered[name]:
			t.Errorf("docs/agents.md gives tool %q scope %q, want %q", name, got, registered[name])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(docScopes)) {
		if _, ok := registered[name]; !ok {
			t.Errorf("docs/agents.md lists %q, which the MCP server does not register", name)
		}
	}

	dm := destructiveLine.FindStringSubmatch(doc)
	if dm == nil {
		t.Fatal("docs/agents.md is missing the destructive tools sentence")
	}
	var gotDestructive []string
	for _, bm := range backtickName.FindAllStringSubmatch(dm[1], -1) {
		gotDestructive = append(gotDestructive, bm[1])
	}
	slices.Sort(gotDestructive)
	slices.Sort(wantDestructive)
	if !slices.Equal(gotDestructive, wantDestructive) {
		t.Errorf("docs/agents.md destructive tools = %v, want %v", gotDestructive, wantDestructive)
	}
}
