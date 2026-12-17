// Package problem writes RFC 9457 application/problem+json errors.
package problem

import (
	"context"
	"encoding/json"
	"net/http"
)

type ctxKey struct{}

// Problem is an RFC 9457 problem detail. RequestID is an extension.
type Problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail"`
	Instance  string `json:"instance"`
	RequestID string `json:"requestId,omitempty"`
}

// WithRequestID stores the request id on the context.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// RequestID returns the id stored by middleware, or an empty string.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// Write sends a problem+json response. The type is a URN so clients can
// branch on it without fetching a document.
func Write(w http.ResponseWriter, r *http.Request, status int, title, detail, slug string) {
	p := Problem{
		Type:      "urn:pixelbox:problem:" + slug,
		Title:     title,
		Status:    status,
		Detail:    detail,
		Instance:  r.URL.Path,
		RequestID: RequestID(r.Context()),
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}
