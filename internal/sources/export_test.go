package sources

import (
	"context"
	"net"
	"net/http"
)

// ReachAt makes s connect to addr for host, past the address guard, so a
// test server can stand in for a public site while every other address stays
// guarded.
func ReachAt(s *Service, host, addr string) {
	tr := s.fetch.client.Transport.(*http.Transport)
	guarded := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == net.JoinHostPort(host, "80") {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		return guarded(ctx, network, address)
	}
}
