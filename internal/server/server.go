// Package server is the Pixelbox HTTP API and playground.
package server

import (
	"context"
	"errors"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/unkey-templates/dockerfile/internal/problem"
	"github.com/unkey-templates/dockerfile/web"
)

const (
	// MaxUploadBytes is the request body cap.
	MaxUploadBytes int64 = 10 << 20

	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
)

// Config is process configuration that does not change per request.
type Config struct {
	Region       string
	DeploymentID string
	MaxUpload    int64
}

type route struct {
	method  string
	path    string
	handler http.HandlerFunc
}

type app struct {
	cfg        Config
	playground []byte
	routes     []route
}

// Handler returns the public HTTP handler.
func Handler(cfg Config) http.Handler {
	if cfg.MaxUpload <= 0 {
		cfg.MaxUpload = MaxUploadBytes
	}
	if cfg.Region == "" {
		cfg.Region = "local"
	}
	a := &app{cfg: cfg, playground: renderPlayground(cfg)}
	a.routes = []route{
		{http.MethodGet, "/", a.home},
		{http.MethodGet, "/healthz", a.health},
		{http.MethodGet, "/openapi.json", a.openAPI},
		{http.MethodGet, "/docs", a.docs},
		{http.MethodGet, "/sample.png", a.sample},
		{http.MethodGet, "/favicon.svg", a.favicon},
		{http.MethodPost, "/v1/images/inspect", a.inspect},
		{http.MethodPost, "/v1/images/convert", a.convert},
		{http.MethodPost, "/v1/qr", a.qr},
	}
	return chain(a)
}

func renderPlayground(cfg Config) []byte {
	dep := ""
	if cfg.DeploymentID != "" {
		dep = " · " + cfg.DeploymentID
	}
	page := web.IndexHTML
	page = strings.ReplaceAll(page, "__REGION__", html.EscapeString(cfg.Region))
	page = strings.ReplaceAll(page, "__DEPLOYMENT__", html.EscapeString(dep))
	return []byte(page)
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	var allowed []string
	for _, rt := range a.routes {
		if rt.path != path {
			continue
		}
		if rt.method == r.Method {
			rt.handler(w, r)
			return
		}
		allowed = append(allowed, rt.method)
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(append([]string{http.MethodOptions}, allowed...), ", "))
		problem.Write(w, r, http.StatusMethodNotAllowed, "Method Not Allowed", "This method is not allowed on "+path+".", "method-not-allowed")
		return
	}
	problem.Write(w, r, http.StatusNotFound, "Not Found", "No route matches "+path+".", "not-found")
}

// NewHTTPServer builds the server with the production timeouts.
func NewHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    1 << 20,
	}
}

// Serve accepts on ln until ctx is cancelled, then drains in-flight requests.
func Serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := NewHTTPServer("", handler)
	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return <-errCh
	case err := <-errCh:
		return err
	}
}

// Probe calls a /healthz URL and returns an error unless the process and
// both libwebp tools are healthy.
func Probe(ctx context.Context, rawURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New("healthz returned " + strconv.Itoa(resp.StatusCode) + ": " + string(body))
	}
	if !strings.Contains(string(body), `"status":"ok"`) && !strings.Contains(string(body), `"status": "ok"`) {
		return errors.New("healthz status is not ok: " + string(body))
	}
	if !strings.Contains(string(body), `"cwebp":true`) && !strings.Contains(string(body), `"cwebp": true`) {
		return errors.New("cwebp is not available: " + string(body))
	}
	if !strings.Contains(string(body), `"dwebp":true`) && !strings.Contains(string(body), `"dwebp": true`) {
		return errors.New("dwebp is not available: " + string(body))
	}
	return nil
}

func contentType(r *http.Request) string {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return ""
	}
	return strings.ToLower(mt)
}
