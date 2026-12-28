package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"
)

type requestKey struct{}

// Request ties database waits, REST errors and MCP tool calls to the same
// request. Generate the id here, without trusting a caller-supplied header.
type Request struct {
	ID      string
	Started time.Time
}

func StartRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestKey{}, NewRequest())
}

func NewRequest() Request {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return Request{ID: hex.EncodeToString(b[:]), Started: time.Now()}
}

func RequestFrom(ctx context.Context) Request {
	r, _ := ctx.Value(requestKey{}).(Request)
	return r
}
