package sources

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
)

// ReachAt makes s connect to addr for host, past the address guard, so a
// test server can stand in for a public site while every other address stays
// guarded.
func ReachAt(s *Service, host, addr string) { reachAt(s, net.JoinHostPort(host, "80"), addr) }

// ReachTLSAt is ReachAt for host over https, trusting the test server's
// certificate.
func ReachTLSAt(s *Service, host, addr string) {
	s.fetch.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	reachAt(s, net.JoinHostPort(host, "443"), addr)
}

func reachAt(s *Service, public, addr string) {
	tr := s.fetch.client.Transport.(*http.Transport)
	guarded := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == public {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		return guarded(ctx, network, address)
	}
}
