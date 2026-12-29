package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/unkeyed/byname/internal/panel"
)

// refusedError is the SSRF guard turning down an address.
type refusedError struct{ addr netip.Addr }

func (e *refusedError) Error() string {
	return fmt.Sprintf("%s is a private, loopback or otherwise non-public address", e.addr)
}

// publicAddr reports whether a page may be fetched from ip: a global
// unicast address outside the private, shared and documentation ranges.
func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64 can reach IPv4 private ranges
	netip.MustParsePrefix("2001:db8::/32"),
}

// PublicClient fetches untrusted URLs without an environment proxy. Unless
// allowPrivate is set, it checks the actual dial address after DNS resolution
// so redirects and rebinding cannot reach private hosts.
func PublicClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !publicAddr(ip) {
				return &refusedError{ip}
			}
			return nil
		}
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConns:          100, // a round visits up to 1000 hosts, most of them once
			MaxIdleConnsPerHost:   1,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("more than 5 redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirect to a %s URL", req.URL.Scheme)
			}
			return nil
		},
	}
}

// page is one fetch's outcome, as source_page stores it.
type page struct {
	url        string
	domain     string
	status     Status
	httpStatus *int
	hash       *string
	self       *bool
	brands     []string
	// readBy is who served the page to Byname, readByDirect or readByTreg,
	// and "" unless status is ok.
	readBy string
	err    string
	// tryTreg is whether the site gave no page, or one with next to no text,
	// that Treg may still be able to read.
	tryTreg bool
}

const (
	readByDirect = "direct"
	readByTreg   = "treg"
)

// thinText is how many characters of text an HTML page needs to pass for
// more than the shell of a page built in the browser.
const thinText = 200

// parsing holds a slot for each page being turned into text, which takes
// several copies of it. The whole process shares them, so waiting on many
// slow sites at once does not mean holding many large pages at once.
var parsing = make(chan struct{}, 4)

var (
	errRoundOver  = errors.New("round ended")
	errDisallowed = errors.New("robots.txt disallows this page")
)

type fetcher struct {
	client  *http.Client
	over    func() bool
	agent   string
	timeout time.Duration
	maxBody int64
	brands  []panel.Brand
	mode    panel.MatchMode
}

func (f *fetcher) get(ctx context.Context, client *http.Client, u *url.URL, limit int64) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", f.agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/markdown;q=0.9,text/plain;q=0.9,*/*;q=0.1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	return resp, body, err
}

// robots reads a host's robots.txt. A missing one (4xx) allows everything.
// One that cannot be read is an error, and the host's pages wait for the
// next refresh rather than being fetched without it.
func (f *fetcher) robots(ctx context.Context, origin *url.URL) (robots, error) {
	resp, body, err := f.get(ctx, f.client, origin.JoinPath("/robots.txt"), 512<<10)
	switch {
	case err != nil:
		return robots{}, err
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return allowAll, nil
	case resp.StatusCode >= 300:
		return robots{}, fmt.Errorf("robots.txt answered HTTP %d", resp.StatusCode)
	}
	return parseRobots(string(body), robotsToken), nil
}

// fetch reads c from its own site, if rules allow it, and matches the brands
// in its text.
func (f *fetcher) fetch(ctx context.Context, c cited, rules robots) page {
	u := c.at
	p := c.page()
	if !rules.allowed(u.RequestURI()) {
		p.status, p.err = StatusDisallowed, errDisallowed.Error()
		return p
	}
	// Only page redirects need a policy check. Fetch redirected origins'
	// robots files through the original client to avoid recursive checks.
	client := *f.client
	byOrigin := map[string]robots{u.Scheme + "://" + strings.ToLower(u.Host): rules}
	var unread error
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := f.client.CheckRedirect(req, via); err != nil {
			return err
		}
		dst := req.URL
		key := dst.Scheme + "://" + strings.ToLower(dst.Host)
		r, known := byOrigin[key]
		if !known {
			r, unread = f.robots(req.Context(), &url.URL{Scheme: dst.Scheme, Host: dst.Host})
			if unread != nil {
				return unread
			}
			if f.over() {
				return errRoundOver
			}
			byOrigin[key] = r
		}
		if !r.allowed(dst.RequestURI()) {
			return errDisallowed
		}
		return nil
	}
	resp, body, err := f.get(ctx, &client, u, f.maxBody)
	switch {
	case errors.Is(err, errRoundOver):
		return p
	case errors.Is(err, errDisallowed):
		p.status, p.err = StatusDisallowed, errDisallowed.Error()
		return p
	case unread != nil:
		return robotsFailure(p, unread)
	case err != nil:
		p = failure(p, err)
		p.tryTreg = p.status == StatusFailed
		return p
	}
	p.httpStatus = &resp.StatusCode
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		p.tryTreg = true
		p.status, p.err = StatusFailed, fmt.Sprintf("HTTP %d", resp.StatusCode)
		return p
	}
	if int64(len(body)) > f.maxBody {
		p.status, p.err = StatusFailed, fmt.Sprintf("larger than %d KiB", f.maxBody>>10)
		return p
	}
	parsing <- struct{}{}
	defer func() { <-parsing }()
	mt := "text/plain"
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mt, _, _ = mime.ParseMediaType(ct)
	}
	var text string
	switch mt {
	case "text/html", "application/xhtml+xml":
		text = htmlText(string(body))
		p.tryTreg = utf8.RuneCountInString(text) < thinText
	case "text/markdown":
		text = markdownText(string(body))
	case "text/plain":
		text = htmlText(string(body))
	default:
		p.status, p.err = StatusFailed, fmt.Sprintf("not a web page (%s)", mt)
		return p
	}
	return f.read(p, readByDirect, body, text)
}

// read is p as a page whose text was read: body is what by served, and text
// what a reader sees in it.
func (f *fetcher) read(p page, by string, body []byte, text string) page {
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	self := false
	p.brands = []string{}
	kinds := map[panel.BrandID]panel.Brand{}
	for _, b := range f.brands {
		kinds[b.ID] = b
	}
	for _, m := range panel.Named(text, f.brands, f.mode) {
		if kinds[m.Brand].Kind == panel.KindSelf {
			self = true
		} else {
			p.brands = append(p.brands, kinds[m.Brand].Name)
		}
	}
	p.status, p.hash, p.self, p.readBy, p.err = StatusOK, &hash, &self, by, ""
	return p
}

func robotsFailure(p page, err error) page {
	p = failure(p, err)
	if p.status == StatusFailed {
		p.err = robotsUnread + p.err
	}
	return p
}

func failure(p page, err error) page {
	var refused *refusedError
	if errors.As(err, &refused) {
		p.status, p.err = StatusRefused, refused.Error()
		return p
	}
	p.status, p.err = StatusFailed, reason(err)
	return p
}

// reason is why a request got no answer, without the URL Go puts in front.
func reason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	if uerr, ok := errors.AsType[*url.Error](err); ok {
		err = uerr.Err
	}
	return err.Error()
}

// hostOf is a URL's host, lowercased and without "www.", as citations
// store their domain.
func hostOf(u *url.URL) string {
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
