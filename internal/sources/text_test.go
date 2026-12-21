package sources

import "testing"

// Only what a reader sees names a brand: never where a link leads, an
// image or a tag.
func TestMarkdownTextIsWhatAReaderSees(t *testing.T) {
	for _, tc := range []struct{ name, md, want string }{
		{"a link keeps its words", `Use [Contoso Gateway](https://northwind.example "Northwind docs") today`, "Use Contoso Gateway today"},
		{"a target with parentheses", `[Contoso](https://en.example/wiki/Contoso_(Northwind)) wins`, "Contoso wins"},
		{"a target in angle brackets", `[Contoso](<https://northwind.example/a b>)`, "Contoso"},
		{"an empty target", `[Contoso]()`, "Contoso"},
		{"an image", `before ![Northwind logo](https://cdn.example/Northwind.png) after`, "before after"},
		{"a linked image", `[![Northwind](https://cdn.example/n.png)](https://northwind.example) Contoso`, "Contoso"},
		{"a link by reference", "See [Contoso][1].\n\n[1]: https://example.com/Northwind \"Northwind\"\n", "See Contoso."},
		{"a footnote is text", "Contoso[^1]\n\n[^1]: Northwind is newer\n", "Contoso[^1] [^1]: Northwind is newer"},
		{"an address in angle brackets", `<https://example.com/Northwind> Contoso`, "Contoso"},
		{"italics with underscores", `_Northwind_ _Contoso_ and __Fabrikam__, but snake_case`, "Northwind Contoso and Fabrikam, but snake_case"},
		{"HTML among it", `<a href="https://northwind.example">Contoso</a><script>Northwind</script> &amp; co`, "Contoso & co"},
		{"parentheses after brackets that are no link", `[Contoso] (Northwind and others)`, "[Contoso] (Northwind and others)"},
	} {
		if got := markdownText(tc.md); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
