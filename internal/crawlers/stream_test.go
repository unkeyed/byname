package crawlers

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/unkeyed/byname/internal/core"
)

// parseWhole is the reference Parse has to agree with: it reads the whole
// body into memory and decodes every record.
func parseWhole(body []byte, now time.Time) (hits []Hit, lines int) {
	keep := func(h Hit, ok bool) {
		lines++
		if ok {
			hits = append(hits, h)
		}
	}
	trimmed := bytes.TrimSpace(body)
	switch {
	case bytes.HasPrefix(trimmed, []byte("[")):
		var records []any
		if err := decoder(trimmed).Decode(&records); err == nil {
			for _, r := range records {
				keep(fromRecord(r, now))
			}
			return hits, lines
		}
	case bytes.HasPrefix(trimmed, []byte("{")):
		if records, ok := objects(trimmed); ok {
			for _, r := range records {
				keep(fromRecord(r, now))
			}
			return hits, lines
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	sc.Buffer(make([]byte, 64*1024), len(trimmed)+1)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r any
		if line[0] == '{' && decoder(line).Decode(&r) == nil {
			keep(fromRecord(r, now))
			continue
		}
		keep(fromLine(string(line), now))
	}
	return hits, lines
}

func decoder(b []byte) *json.Decoder {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d
}

func objects(b []byte) ([]any, bool) {
	d := decoder(b)
	var out []any
	for {
		var r any
		err := d.Decode(&r)
		if errors.Is(err, io.EOF) {
			return out, true
		}
		if err != nil {
			return nil, false
		}
		out = append(out, r)
	}
}

func readWhole(body io.Reader, encoding string) ([]byte, error) {
	br := bufio.NewReader(body)
	var r io.Reader = br
	magic, _ := br.Peek(2)
	if strings.EqualFold(strings.TrimSpace(encoding), "gzip") || len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("%w: the body is not valid gzip: %v", core.ErrInvalid, err)
		}
		defer gz.Close()
		r = gz
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxBody+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the body failed: %v", core.ErrInvalid, err)
	}
	if len(raw) > MaxBody {
		return nil, fmt.Errorf("%w: the body is over %d MiB once unzipped; send smaller batches", core.ErrInvalid, MaxBody>>20)
	}
	return raw, nil
}

// agree checks Parse against the reference, reading the body in pieces of
// several sizes.
func agree(t testing.TB, body []byte) {
	t.Helper()
	readers := map[string]io.Reader{"whole": bytes.NewReader(body), "data with EOF": iotest.DataErrReader(bytes.NewReader(body))}
	if len(body) < 10_000 {
		readers["byte by byte"] = iotest.OneByteReader(bytes.NewReader(body))
	}
	for name, r := range readers {
		hits, lines, err := Parse(r, now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// A record that spells one field in two letter cases has either
		// value, by map order, so the reference gets a few tries.
		var want []Hit
		var n int
		same := false
		for try := 0; try < 50 && !same; try++ {
			want, n = parseWhole(body, now)
			same = n == lines && slices.Equal(hits, want)
		}
		if !same {
			t.Fatalf("%s: Parse(%.2000q) =\n%+v, %d lines; want\n%+v, %d lines", name, body, hits, lines, want, n)
		}
	}
}

const accessLine = `1.2.3.4 - - [06/Dec/2026:10:15:32 +0000] "GET /p?q=1 HTTP/1.1" 200 1 "-" "GPTBot/1.1"`

// pieces are joined into bodies. Alone or together they cover every shape
// Parse takes and the ways each one breaks. The first records are valid.
var pieces = []string{
	`{"ua":"GPTBot/1.1","path":"/a"}`,
	`{"ua":"gPTbOT/1.1","path":"/case"}`,
	`{"ua":"Mozilla/5.0 Chrome/131","path":"/b"}`,
	`{"ua":["ClaudeBot/1.0"],"path":"/list","status":404,"ip":"10.0.0.1"}`,
	`{"proxy":{"userAgent":["ChatGPT-User/1.0"],"path":"/nested","timestamp":1573817250172}}`,
	`{"ua":"\u0047PTBot/1.1","path":"/escaped"}`,
	`{"ua":"GPT\u0042ot","path":"\/slash"}`,
	`{"ua":"GPT%42ot","path":"/percent"}`,
	"{\"ua\":\"M\u0130stralAI-User/1.0\",\"path\":\"/dotted\"}",
	"{\"ua\":\"DuckAss\u0130stBot \u212a\",\"path\":\"/kelvin\"}",
	"{\"ua\":\"GPTBot \xff\xfe\",\"path\":\"/\xc3\"}",
	"{\n  \"ua\": \"GPTBot/1.1\",\n  \"path\": \"/pretty\"\n}",
	"{\"events\":[\n{\"ua\":\"GPTBot\",\"path\":\"/inner\"}\n]}",
	`{"message":"1.2.3.4 - - [06/Dec/2026:10:15:32 +0000] \"GET /m HTTP/1.1\" 200 1 \"-\" \"CCBot/2.0\""}`,
	`{"log":"GPTBot"}`,
	`{}`,
	"{\"a\":\n" + accessLine + "\n}",
	`{}{}`, `{"ua":"GPTBot"} trailing`, `{"ua":"GPTBot"},`,
	`[{"ua":"GPTBot","path":"/in-array"},{"ua":"x"}]`, `[`, `]`, `[]`, `[1,]`, `[1 2]`, `[}`, `,`, `null`, `12`, `"GPTBot"`, `tru`,
	`{"ua":"GPTBot","pa`, `{"ua":"GPTBot"`, `{"ua":}`, `}`,
	accessLine,
	`[x - - [06/Dec/2026:10:15:32 +0000] "GET /bracket HTTP/1.1" 200 1 "GPTBot/1.1"`,
	`{x - - [06/Dec/2026:10:15:32 +0000] "GET /brace HTTP/1.1" 200 1 "-" "a \"b\" GPTBot"`,
	`1.2.3.4 - - [06/Dec/2026:10:15:32 +0000] "GET /p HTTP/1.1" 200 1 "-" "Mozilla/5.0"`,
	"garbage", "GPTBot",
}

var gaps = []string{"\n", "\r\n", "\n\n", "", " ", ",", ",\n", "\u00a0", "\n\u00a0\n", "\v\n", "\t", "\u2028"}

func TestParseAgreesWithReadingTheWholeBody(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.*")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		agree(t, body)
		for i := 0; i < len(body); i += 5 {
			agree(t, body[:i])
			broken := bytes.Clone(body)
			broken[i] ^= 0x11
			agree(t, broken)
		}
	}
	for _, a := range pieces {
		for _, gap := range gaps {
			agree(t, []byte(gap+a+gap))
			for _, b := range pieces {
				agree(t, []byte(a+gap+b))
			}
		}
	}
	r := rand.New(rand.NewSource(1))
	for range 3000 {
		agree(t, randomBody(r, 0))
	}
}

// Lines and records longer than what is read at a time.
func TestParseAgreesOnLongLines(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewSource(2))
	for range 60 {
		agree(t, randomBody(r, 1+r.Intn(3*bufferSize)))
	}
	long := strings.Repeat("x", bufferSize)
	for _, n := range []int{bufferSize - 1, bufferSize, bufferSize + 1, 5 * bufferSize} {
		fill := strings.Repeat("x", n)
		array := "[" + strings.Repeat(`{"ua":"GPTBot","path":"/a"},`, n/28) + "{}"
		for _, body := range []string{
			fill, "\n" + fill, fill + "\n" + accessLine, fill + accessLine,
			`{"ua":"GPTBot","path":"/` + fill + `"}`,
			`{"pad":"` + fill + `"}{"ua":"GPTBot"}` + "\n{}{}",
			`{"pad":"` + fill + "\"}\n" + `{"ua":"GPTBot"`,
			array + "]", array, array + "]\n" + accessLine, array + "}\n" + accessLine,
			strings.Repeat(" ", n) + accessLine,
			"[" + fill + " - - [06/Dec/2026:10:15:32 +0000] \"GET /" + long + " HTTP/1.1\" 200 1 \"-\" \"GPTBot\"",
			"x - - [" + fill + "] \"GET / HTTP/1.1\" 200 1 \"-\" \"GPTBot\"",
		} {
			agree(t, []byte(body))
		}
	}
}

func randomBody(r *rand.Rand, pad int) []byte {
	var b bytes.Buffer
	gap := gaps[r.Intn(len(gaps))]
	n := 1 + r.Intn(8)
	at := r.Intn(n)
	array := r.Intn(3) == 0
	if array {
		b.WriteByte('[')
	}
	for i := range n {
		p := pieces[r.Intn(len(pieces))]
		if r.Intn(6) > 0 {
			p = pieces[r.Intn(16)]
		}
		if i == at && pad > 0 {
			fill := strings.Repeat(string("x {"[r.Intn(3)]), pad)
			p = strings.Replace(p, `"path":"`, `"path":"`+fill, 1)
			if r.Intn(4) == 0 {
				p = fill + p
			}
		}
		b.WriteString(p)
		if array && i < n-1 {
			b.WriteByte(',')
		}
		if r.Intn(6) == 0 {
			b.WriteString(gaps[r.Intn(len(gaps))])
		} else {
			b.WriteString(gap)
		}
	}
	if array && r.Intn(6) > 0 {
		b.WriteByte(']')
	}
	return b.Bytes()
}

func FuzzParse(f *testing.F) {
	files, err := filepath.Glob("testdata/*.*")
	if err != nil {
		f.Fatal(err)
	}
	for _, name := range files {
		body, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(body)
	}
	r := rand.New(rand.NewSource(3))
	for range 200 {
		f.Add(randomBody(r, 0))
	}
	f.Fuzz(func(t *testing.T, body []byte) { agree(t, body) })
}

// The body's limit and errors, gzipped or not, cut off anywhere.
func TestOpenBodyAgreesWithReadingTheWholeBody(t *testing.T) {
	t.Parallel()
	compress := func(b []byte) []byte {
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		w.Write(b)
		w.Close()
		return gz.Bytes()
	}
	check := func(name string, body []byte, encoding string, tail error) {
		t.Helper()
		reader := func() io.Reader {
			if tail == nil {
				return bytes.NewReader(body)
			}
			return io.MultiReader(bytes.NewReader(body), iotest.ErrReader(tail))
		}
		var hits, want []Hit
		var lines, n int
		r, err := openBody(reader(), encoding)
		if err == nil {
			hits, lines, err = Parse(r, now)
		}
		raw, wantErr := readWhole(reader(), encoding)
		if wantErr == nil {
			want, n = parseWhole(raw, now)
		}
		if fmt.Sprint(err) != fmt.Sprint(wantErr) || errors.Is(err, core.ErrInvalid) != errors.Is(wantErr, core.ErrInvalid) {
			t.Fatalf("%s: err = %v; want %v", name, err, wantErr)
		}
		if lines != n || !slices.Equal(hits, want) {
			t.Fatalf("%s: %d hits, %d lines; want %d, %d", name, len(hits), lines, len(want), n)
		}
	}
	for _, file := range []string{"cloudflare.ndjson", "vercel.json", "combined.log"} {
		plain, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		gz := compress(plain)
		for i := range len(gz) + 1 {
			check(fmt.Sprintf("%s: %d bytes of gzip", file, i), gz[:i], "", nil)
			check(fmt.Sprintf("%s: %d bytes of gzip, said to be", file, i), gz[:i], " GZIP", nil)
		}
		for i := range len(plain) + 1 {
			check(fmt.Sprintf("%s: cut off after %d", file, i), plain[:i], "", io.ErrUnexpectedEOF)
		}
		check(file+": not gzip", plain, "gzip", nil)
		gz[len(gz)-6] ^= 1
		check(file+": wrong checksum", gz, "", nil)
	}
	records := bytes.Repeat([]byte(`{"ua":"Mozilla","path":"/"}`+"\n"), MaxBody/28+2)
	array := append([]byte("[]"), bytes.Repeat([]byte(" "), MaxBody)...)
	for _, n := range []int{MaxBody, MaxBody + 1, MaxBody + 2} {
		for name, body := range map[string][]byte{"records": records[:n], "array": array[:n]} {
			check(fmt.Sprintf("%s of %d", name, n), body, "", nil)
			check(fmt.Sprintf("gzipped %s of %d", name, n), compress(body), "", nil)
		}
	}
}

func TestMayNameEveryCrawler(t *testing.T) {
	var f filter
	for _, c := range registry {
		for _, ua := range []string{c.Token, strings.ToUpper(c.Token), strings.ToLower(c.Token)} {
			quoted, err := json.Marshal(map[string]string{"ua": ua})
			if err != nil {
				t.Fatal(err)
			}
			if !f.mayName([]byte(ua)) || !f.mayName(quoted) {
				t.Errorf("mayName(%s) = false", ua)
			}
		}
	}
	if f.mayName([]byte(`{"ua":"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"}`)) {
		t.Error("mayName is true for a line without a registry token")
	}
}

func BenchmarkParse(b *testing.B) {
	record := func(ua string) string {
		return `{"id":"00000000000000000001","source":"lambda","host":"www.example.com","timestamp":1573817250172,"message":"","proxy":{"timestamp":1573817250172,"method":"GET","host":"www.example.com","path":"/blog/post?utm=x","userAgent":["` + ua + `"],"referer":"https://example.com","statusCode":200,"clientIp":"203.0.113.5","region":"sfo1"}}`
	}
	other := record("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36")
	ai := record("Mozilla/5.0 (compatible; GPTBot/1.2; +https://openai.com/gptbot)")
	mixed := slices.Repeat([]string{other}, 10_000)
	for i := 0; i < len(mixed); i += 50 {
		mixed[i] = ai
	}
	for name, body := range map[string]string{
		"ndjson":  strings.Join(mixed, "\n"),
		"array":   "[" + strings.Join(mixed, ",") + "]",
		"only-ai": strings.Join(slices.Repeat([]string{ai}, 10_000), "\n"),
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				if _, n, err := Parse(strings.NewReader(body), now); n != 10_000 || err != nil {
					b.Fatal(n, err)
				}
			}
		})
	}
}
