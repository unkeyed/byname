package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/unkeyed/byname/internal/core"
)

// compressMin is the smallest JSON body worth compressing: anything less
// already fits in one packet.
const compressMin = 1024

// compresses is whether a route's JSON may be compressed: only reads that
// need nothing but results:read. Compressing a body that holds a secret next
// to text a request can influence leaks the secret through the body's size
// (BREACH), so keys, sign-in, accounts, OAuth and any new kind of route stay
// uncompressed. A results:read route never returns a secret.
func (rt route) compresses() bool {
	return strings.HasPrefix(rt.pattern, "GET ") && rt.access == needs(core.ResultsRead)
}

// compressible marks the writer of a route that compresses, for writeJSON.
// Everything a handler writes itself, such as a logo, goes out unchanged.
type compressible struct {
	http.ResponseWriter
	gzip bool            // the client takes gzip
	left <-chan struct{} // closed when the client is gone
}

func (c compressible) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// Level 9 takes about ten times as long as 5 and saves little more.
var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, 5)
	return w
}}

// encodingSlots limits how many gzipped bodies are built at once. More than one a
// processor finishes none sooner, and each holds its whole JSON body and a
// gzip writer: 50 large reports together ran a 256 MB container out of memory.
var encodingSlots = make(chan struct{}, runtime.GOMAXPROCS(0))

// writeJSON sends v, gzipped if it is large enough and the client takes gzip.
// It builds a gzipped body before it sends any of it, so a slow or dropped
// client holds only the compressed bytes, never a slot or the full body.
func (c compressible) writeJSON(code int, v any) {
	body := jsonBody{to: c, code: code}
	if !c.gzip {
		if err := json.NewEncoder(&body).Encode(v); err != nil && !body.started {
			c.WriteHeader(code)
		}
		return
	}
	if !body.build(v) {
		return
	}
	c.Header().Set("Content-Length", strconv.Itoa(body.buf.Len()))
	c.WriteHeader(code)
	_, _ = c.Write(body.buf.Bytes())
}

// jsonBody takes the encoder's output: into buf for a client that takes gzip,
// else straight to the client. The encoder writes a value in one call, so the
// first write tells the size without another copy of the body.
type jsonBody struct {
	to      compressible
	code    int
	started bool
	zip     *gzip.Writer
	buf     bytes.Buffer
}

// build encodes v into buf. It is false when the client left first.
func (b *jsonBody) build(v any) bool {
	select {
	case encodingSlots <- struct{}{}:
	case <-b.to.left:
		return false
	}
	defer func() { <-encodingSlots }()
	_ = json.NewEncoder(b).Encode(v)
	if b.zip != nil {
		_ = b.zip.Close()
		b.zip.Reset(nil) // the pool must not keep the body alive
		gzipWriters.Put(b.zip)
		b.to.Header().Set("Content-Encoding", "gzip")
	}
	return true
}

func (b *jsonBody) Write(p []byte) (int, error) {
	if !b.started {
		b.started = true
		if len(p) >= compressMin {
			// Also when this client takes no gzip: a cache must not hand
			// either copy to a client that asked for the other.
			b.to.Header().Add("Vary", "Accept-Encoding")
			if b.to.gzip {
				b.zip = gzipWriters.Get().(*gzip.Writer)
				b.zip.Reset(&b.buf)
			}
		}
		if !b.to.gzip {
			b.to.WriteHeader(b.code)
		}
	}
	switch {
	case b.zip != nil:
		return b.zip.Write(p)
	case b.to.gzip:
		return b.buf.Write(p)
	}
	return b.to.Write(p)
}
