package httpapi

import (
	"io"
	"net/http"
	"strings"

	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/crawlers"
)

// ingestCrawlerLogs is public: the service checks the ingest token, which
// arrives as a bearer token or, for drains that take only a URL, as
// ?token=. It checks it before it reads the body.
func (s *server) ingestCrawlerLogs(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	token := r.URL.Query().Get("token")
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		if scheme, rest, ok := strings.Cut(h, " "); ok && strings.EqualFold(scheme, "Bearer") {
			h = strings.TrimSpace(rest)
		}
		token = h
	}
	v, err := s.svc.Crawlers.Ingest(r.Context(), token, r.Body, r.Header.Get("Content-Encoding"))
	return respond(w, http.StatusAccepted, v, err)
}

// fastlyChallenge answers the check Fastly makes before it streams logs
// to a host: * accepts every Fastly service, since each request still
// needs the ingest token.
func (s *server) fastlyChallenge(w http.ResponseWriter, _ *http.Request, _ core.Actor) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, err := io.WriteString(w, "*\n")
	return err
}

func (s *server) crawlerSummary(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	days, err := queryInt(r, "days")
	if err != nil {
		return err
	}
	v, err := s.svc.Crawlers.Summary(r.Context(), days)
	return respond(w, http.StatusOK, v, err)
}

func (s *server) crawlerHits(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	q := r.URL.Query()
	f := crawlers.HitFilter{Crawler: q.Get("crawler"), Path: q.Get("path"), Before: q.Get("before")}
	var err error
	if f.Limit, err = queryInt(r, "limit"); err != nil {
		return err
	}
	v, err := s.svc.Crawlers.Hits(r.Context(), f)
	return respond(w, http.StatusOK, v, err)
}

func (s *server) rotateCrawlerToken(w http.ResponseWriter, r *http.Request, _ core.Actor) error {
	v, err := s.svc.Crawlers.RotateToken(r.Context())
	return respond(w, http.StatusCreated, v, err)
}
