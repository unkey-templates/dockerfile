package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

func TestPagesAndHealth(t *testing.T) {
	h := Handler(Config{Region: "us-east-1", DeploymentID: "dep_123"})
	for _, path := range []string{"/", "/healthz", "/openapi.json", "/docs", "/sample.png", "/favicon.svg"} {
		rec := do(h, httptest.NewRequest(http.MethodGet, path, nil))
		if path == "/healthz" {
			continue
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status %d body %s", path, rec.Code, rec.Body.String())
		}
	}

	home := do(h, httptest.NewRequest(http.MethodGet, "/", nil))
	body := home.Body.String()
	if !strings.Contains(body, "Pixelbox") || !strings.Contains(body, "/docs") || !strings.Contains(body, "/openapi.json") {
		t.Fatal("playground missing expected copy")
	}
	if strings.Contains(body, "__REGION__") || !strings.Contains(body, "us-east-1") || !strings.Contains(body, "dep_123") {
		t.Fatal("region was not rendered")
	}
	if strings.Contains(body, "\u2014") || strings.Contains(body, "\u2013") {
		t.Fatal("playground contains a dash character that is not a hyphen")
	}
	escaped := do(Handler(Config{Region: `<script>`}), httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(escaped.Body.String(), "&lt;script&gt;") || strings.Contains(escaped.Body.String(), "Region <script>") {
		t.Fatal("region was not escaped")
	}

	docs := do(h, httptest.NewRequest(http.MethodGet, "/docs", nil))
	docsBody := strings.ToLower(docs.Body.String())
	if !strings.Contains(docsBody, "openapi.json") || !strings.Contains(docsBody, "scalar") {
		t.Fatal(docs.Body.String())
	}

	spec := do(h, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if !strings.Contains(spec.Header().Get("Content-Type"), "application/json") {
		t.Fatal(spec.Header().Get("Content-Type"))
	}
	var doc map[string]any
	if err := json.Unmarshal(spec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi %v", doc["openapi"])
	}
	paths := doc["paths"].(map[string]any)
	for _, p := range []string{"/", "/healthz", "/openapi.json", "/docs", "/sample.png", "/v1/images/inspect", "/v1/images/convert", "/v1/qr"} {
		if _, ok := paths[p]; !ok {
			t.Fatalf("missing path %s", p)
		}
	}

	sample := do(h, httptest.NewRequest(http.MethodGet, "/sample.png", nil))
	if _, err := png.Decode(bytes.NewReader(sample.Body.Bytes())); err != nil {
		t.Fatal(err)
	}

	health := do(h, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	var healthBody struct {
		Status  string `json:"status"`
		Service string `json:"service"`
		Tools   struct {
			Cwebp bool `json:"cwebp"`
			Dwebp bool `json:"dwebp"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(health.Body.Bytes(), &healthBody); err != nil {
		t.Fatal(err)
	}
	if healthBody.Service != "pixelbox" {
		t.Fatal(healthBody)
	}
	wantC, _ := exec.LookPath("cwebp")
	wantD, _ := exec.LookPath("dwebp")
	if healthBody.Tools.Cwebp != (wantC != "") || healthBody.Tools.Dwebp != (wantD != "") {
		t.Fatalf("%+v", healthBody)
	}
	if wantC != "" && wantD != "" {
		if health.Code != http.StatusOK || healthBody.Status != "ok" {
			t.Fatalf("status %d %+v", health.Code, healthBody)
		}
	} else if health.Code != http.StatusServiceUnavailable || healthBody.Status != "degraded" {
		t.Fatalf("status %d %+v", health.Code, healthBody)
	}
}

func TestProblemResponses(t *testing.T) {
	h := Handler(Config{})
	missing := do(h, httptest.NewRequest(http.MethodGet, "/nope", nil))
	assertProblem(t, missing, http.StatusNotFound)

	method := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	method.Header.Set("X-Request-Id", "trace-1")
	denied := do(h, method)
	p := assertProblem(t, denied, http.StatusMethodNotAllowed)
	if denied.Header().Get("X-Request-Id") != "trace-1" {
		t.Fatal(denied.Header().Get("X-Request-Id"))
	}
	if p["requestId"] != "trace-1" {
		t.Fatalf("%v", p["requestId"])
	}
	if !strings.Contains(denied.Header().Get("Allow"), "GET") {
		t.Fatal(denied.Header().Get("Allow"))
	}

	badID := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	badID.Header.Set("X-Request-Id", "not valid")
	rec := do(h, badID)
	got := rec.Header().Get("X-Request-Id")
	if got == "not valid" || len(got) != 32 {
		t.Fatalf("request id %q", got)
	}
}

func TestInspectAndConvert(t *testing.T) {
	h := Handler(Config{})
	pngBytes := solidPNG(t, 100, 50, color.NRGBA{R: 255, A: 255})
	body, ctype := multipartBody(t, nil, "red.png", pngBytes)
	req := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", body)
	req.Header.Set("Content-Type", ctype)
	rec := do(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var report struct {
		Format      string   `json:"format"`
		Width       int      `json:"width"`
		Height      int      `json:"height"`
		AspectRatio float64  `json:"aspectRatio"`
		Bytes       int      `json:"bytes"`
		SHA256      string   `json:"sha256"`
		Palette     []string `json:"palette"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pngBytes)
	if report.Format != "png" || report.Width != 100 || report.Height != 50 || report.AspectRatio != 2 {
		t.Fatalf("%+v", report)
	}
	if report.Bytes != len(pngBytes) || report.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("%+v", report)
	}
	if len(report.Palette) != 1 || report.Palette[0] != "#ff0000" {
		t.Fatalf("%v", report.Palette)
	}

	raw := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", bytes.NewReader(jpegBytes(t)))
	raw.Header.Set("Content-Type", "image/jpeg")
	jpegRec := do(h, raw)
	if jpegRec.Code != http.StatusOK {
		t.Fatalf("%d %s", jpegRec.Code, jpegRec.Body.String())
	}

	mismatch := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", bytes.NewReader(pngBytes))
	mismatch.Header.Set("Content-Type", "image/jpeg")
	assertProblem(t, do(h, mismatch), http.StatusBadRequest)

	garbage := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", strings.NewReader("not an image"))
	garbage.Header.Set("Content-Type", "image/png")
	assertProblem(t, do(h, garbage), http.StatusBadRequest)

	plain := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", strings.NewReader("hi"))
	plain.Header.Set("Content-Type", "text/plain")
	assertProblem(t, do(h, plain), http.StatusUnsupportedMediaType)

	emptyForm, emptyType := multipartBody(t, map[string]string{"note": "x"}, "", nil)
	emptyReq := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", emptyForm)
	emptyReq.Header.Set("Content-Type", emptyType)
	assertProblem(t, do(h, emptyReq), http.StatusBadRequest)

	fields := map[string]string{"format": "png", "width": "50", "height": "50", "fit": "inside", "quality": "80"}
	cBody, cType := multipartBody(t, fields, "red.png", pngBytes)
	cReq := httptest.NewRequest(http.MethodPost, "/v1/images/convert", cBody)
	cReq.Header.Set("Content-Type", cType)
	converted := do(h, cReq)
	if converted.Code != http.StatusOK {
		t.Fatalf("%d %s", converted.Code, converted.Body.String())
	}
	if converted.Header().Get("Content-Type") != "image/png" {
		t.Fatal(converted.Header().Get("Content-Type"))
	}
	if converted.Header().Get("X-Image-Width") != "50" || converted.Header().Get("X-Image-Height") != "25" {
		t.Fatalf("size headers %s %s", converted.Header().Get("X-Image-Width"), converted.Header().Get("X-Image-Height"))
	}
	if converted.Header().Get("X-Original-Bytes") != strconv.Itoa(len(pngBytes)) {
		t.Fatal(converted.Header().Get("X-Original-Bytes"))
	}
	if converted.Header().Get("X-Output-Bytes") != strconv.Itoa(converted.Body.Len()) {
		t.Fatal(converted.Header().Get("X-Output-Bytes"))
	}
	if _, err := strconv.Atoi(converted.Header().Get("X-Processing-Ms")); err != nil {
		t.Fatal(err)
	}

	for _, fields := range []map[string]string{
		{"format": "gif"},
		{"quality": "0"},
		{"quality": "101"},
		{"fit": "stretch"},
		{"fit": "cover", "width": "40"},
		{"width": "-1"},
		{"width": "9000"},
	} {
		b, ct := multipartBody(t, fields, "red.png", pngBytes)
		r := httptest.NewRequest(http.MethodPost, "/v1/images/convert", b)
		r.Header.Set("Content-Type", ct)
		assertProblem(t, do(h, r), http.StatusBadRequest)
	}

	rawConvert := httptest.NewRequest(http.MethodPost, "/v1/images/convert", bytes.NewReader(pngBytes))
	rawConvert.Header.Set("Content-Type", "image/png")
	assertProblem(t, do(h, rawConvert), http.StatusUnsupportedMediaType)
}

func TestWebPHTTP(t *testing.T) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		t.Skip("cwebp not installed")
	}
	if _, err := exec.LookPath("dwebp"); err != nil {
		t.Skip("dwebp not installed")
	}
	h := Handler(Config{})
	pngBytes := solidPNG(t, 32, 32, color.NRGBA{R: 20, G: 90, B: 70, A: 255})
	body, ctype := multipartBody(t, map[string]string{"format": "webp", "width": "16", "height": "16", "fit": "cover", "quality": "70"}, "in.png", pngBytes)
	req := httptest.NewRequest(http.MethodPost, "/v1/images/convert", body)
	req.Header.Set("Content-Type", ctype)
	rec := do(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "image/webp") {
		t.Fatal(rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("X-Image-Width") != "16" || rec.Header().Get("X-Image-Height") != "16" {
		t.Fatalf("%s %s", rec.Header().Get("X-Image-Width"), rec.Header().Get("X-Image-Height"))
	}
	inspect := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", bytes.NewReader(rec.Body.Bytes()))
	inspect.Header.Set("Content-Type", "image/webp")
	out := do(h, inspect)
	if out.Code != http.StatusOK {
		t.Fatalf("%d %s", out.Code, out.Body.String())
	}
	var report struct {
		Format string `json:"format"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Format != "webp" || report.Width != 16 || report.Height != 16 {
		t.Fatalf("%+v", report)
	}
}

func TestQRHTTP(t *testing.T) {
	h := Handler(Config{})
	pngRec := postJSON(t, h, "/v1/qr", `{"text":"https://unkey.com","format":"png","size":256,"fg":"#111111","bg":"#ffffff"}`)
	if pngRec.Code != http.StatusOK || pngRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%d %s %s", pngRec.Code, pngRec.Header().Get("Content-Type"), pngRec.Body.String())
	}
	img, err := png.Decode(bytes.NewReader(pngRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 256 {
		t.Fatal(img.Bounds())
	}

	svgRec := postJSON(t, h, "/v1/qr", `{"text":"pixelbox","format":"svg","size":128,"fg":"#abc","bg":"#fff"}`)
	if svgRec.Code != http.StatusOK || !strings.Contains(svgRec.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("%d %s", svgRec.Code, svgRec.Header().Get("Content-Type"))
	}
	if !strings.Contains(svgRec.Body.String(), "<svg") {
		t.Fatal(svgRec.Body.String()[:80])
	}

	defaults := postJSON(t, h, "/v1/qr", `{"text":"hi"}`)
	if defaults.Code != http.StatusOK {
		t.Fatalf("%d %s", defaults.Code, defaults.Body.String())
	}

	for _, body := range []string{
		`{}`,
		`{"text":""}`,
		`{"text":"   "}`,
		`{"text":"` + strings.Repeat("a", 2049) + `"}`,
		`{"text":"ok","format":"gif"}`,
		`{"text":"ok","size":127}`,
		`{"text":"ok","size":1025}`,
		`{"text":"ok","fg":"red"}`,
		`{"text":"ok","fg":"#gg0000"}`,
		`{"text":"ok","fg":"#ffffff","bg":"#ffffff"}`,
		`not-json`,
	} {
		rec := postJSON(t, h, "/v1/qr", body)
		assertProblem(t, rec, http.StatusBadRequest)
	}
	wrong := httptest.NewRequest(http.MethodPost, "/v1/qr", strings.NewReader(`{"text":"ok"}`))
	wrong.Header.Set("Content-Type", "text/plain")
	assertProblem(t, do(h, wrong), http.StatusUnsupportedMediaType)
}

func TestOversize(t *testing.T) {
	h := Handler(Config{})
	payload := bytes.Repeat([]byte("a"), int(MaxUploadBytes)+1)
	req := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "image/png")
	assertProblem(t, do(h, req), http.StatusRequestEntityTooLarge)

	chunked := httptest.NewRequest(http.MethodPost, "/v1/images/inspect", bytes.NewReader(payload))
	chunked.Header.Set("Content-Type", "image/png")
	chunked.ContentLength = -1
	assertProblem(t, do(h, chunked), http.StatusRequestEntityTooLarge)
}

func TestTimeoutsAndShutdown(t *testing.T) {
	srv := NewHTTPServer(":8080", Handler(Config{}))
	if srv.ReadHeaderTimeout != 5*time.Second || srv.ReadTimeout != 30*time.Second || srv.WriteTimeout != 60*time.Second || srv.IdleTimeout != 120*time.Second {
		t.Fatalf("%v %v %v %v", srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- Serve(ctx, ln, Handler(Config{}))
	}()
	url := "http://" + ln.Addr().String() + "/healthz"
	var resp *http.Response
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err = http.Get(url)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatal(resp.StatusCode)
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timed out")
	}
}

func TestProbe(t *testing.T) {
	ts := httptest.NewServer(Handler(Config{}))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := Probe(ctx, ts.URL+"/healthz")
	_, cwebpErr := exec.LookPath("cwebp")
	_, dwebpErr := exec.LookPath("dwebp")
	if cwebpErr == nil && dwebpErr == nil {
		if err != nil {
			t.Fatal(err)
		}
	} else if err == nil {
		t.Fatal("expected probe failure without webp tools")
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"degraded","service":"pixelbox","tools":{"cwebp":false,"dwebp":true}}`))
	}))
	defer bad.Close()
	if err := Probe(context.Background(), bad.URL); err == nil {
		t.Fatal("expected unhealthy probe")
	}
}

func do(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func assertProblem(t *testing.T, rec *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("content type %s", rec.Header().Get("Content-Type"))
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"type", "title", "status", "detail", "instance"} {
		if body[key] == nil || body[key] == "" {
			t.Fatalf("missing %s in %s", key, rec.Body.String())
		}
	}
	if int(body["status"].(float64)) != status {
		t.Fatalf("problem status %v", body["status"])
	}
	if !strings.HasPrefix(body["type"].(string), "urn:pixelbox:problem:") {
		t.Fatal(body["type"])
	}
	return body
}

func multipartBody(t *testing.T, fields map[string]string, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if filename != "" {
		part, err := w.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, w.FormDataContentType()
}

func postJSON(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return do(h, req)
}

func solidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 12, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 12; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
