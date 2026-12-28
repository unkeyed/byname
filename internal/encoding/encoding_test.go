package encoding

import (
	"net/http"
	"testing"
)

func TestPick(t *testing.T) {
	for _, tc := range []struct {
		accept []string
		want   string
	}{
		{nil, ""},
		{[]string{""}, ""},
		{[]string{"identity"}, ""},
		{[]string{"deflate, zstd"}, ""},
		{[]string{"gzip, deflate, br, zstd"}, "br"},
		{[]string{"gzip, deflate"}, "gzip"},
		{[]string{"GZip"}, "gzip"},
		{[]string{"x-gzip"}, "gzip"},
		{[]string{"deflate", "gzip"}, "gzip"},
		{[]string{"gzip;q=0"}, ""},
		{[]string{"gzip; q=0.000, br;q=0"}, ""},
		{[]string{"br;q=0, gzip"}, "gzip"},
		{[]string{"br;q=0.5, gzip;Q=0.8"}, "gzip"},
		{[]string{"*"}, "br"},
		{[]string{"br;q=0, *"}, "gzip"},
		{[]string{"*;q=0"}, ""},
		{[]string{"gzip, *;q=0"}, "gzip"},
		{[]string{"identity, gzip;q=0.5"}, ""},
		{[]string{"identity;q=0.5, gzip"}, "gzip"},
		{[]string{"identity, gzip"}, "gzip"},
		{[]string{"identity;q=0"}, ""},
		{[]string{"gzip;q=nope"}, ""},
		{[]string{"gzip;q=NaN"}, ""},
		{[]string{"gzip;q=-1"}, ""},
		{[]string{"notgzip, brr"}, ""},
	} {
		if got := Pick(http.Header{"Accept-Encoding": tc.accept}, "br", "gzip"); got != tc.want {
			t.Errorf("Pick(%q) = %q, want %q", tc.accept, got, tc.want)
		}
	}
}
