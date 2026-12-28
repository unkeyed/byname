// Package encoding picks the content coding for a response body.
package encoding

import (
	"net/http"
	"strconv"
	"strings"
)

// Pick returns the coding in offers that the request's Accept-Encoding ranks
// highest, the earlier offer on a tie, or "" to send the body as it is.
// Without the header the answer is "", as an old client may not decode
// anything. A client that refuses every offer and identity too still gets the
// body as it is: RFC 9110 allows that, and it beats a 406.
func Pick(h http.Header, offers ...string) string {
	q := map[string]float64{}
	for item := range strings.SplitSeq(strings.Join(h.Values("Accept-Encoding"), ","), ",") {
		coding, params, _ := strings.Cut(item, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding == "x-gzip" {
			coding = "gzip"
		}
		if coding != "" {
			q[coding] = weight(params)
		}
	}
	// identity counts only when the client ranks it above a coding by name.
	best, pick := q["identity"], ""
	for _, offer := range offers {
		rank, ok := q[offer]
		if !ok {
			rank = q["*"]
		}
		if rank > 0 && (rank > best || pick == "" && rank == best) {
			best, pick = rank, offer
		}
	}
	return pick
}

// weight reads the q parameter, 1 when there is none. A malformed one refuses
// the coding, since sending the body as it is always works.
func weight(params string) float64 {
	for p := range strings.SplitSeq(params, ";") {
		name, value, _ := strings.Cut(p, "=")
		if !strings.EqualFold(strings.TrimSpace(name), "q") {
			continue
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || !(q >= 0 && q <= 1) {
			return 0
		}
		return q
	}
	return 1
}
