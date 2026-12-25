package server

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/unkey-templates/dockerfile/internal/media"
	"github.com/unkey-templates/dockerfile/internal/problem"
	"github.com/unkey-templates/dockerfile/internal/qrgen"
	"github.com/unkey-templates/dockerfile/web"
)

var rawFormats = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpeg",
	"image/webp": "webp",
	"image/gif":  "gif",
}

var (
	errUploadTooLarge = errors.New("upload too large")
	errUnsupported    = errors.New("unsupported media")
	errBadForm        = errors.New("bad form")
	errMissingFile    = errors.New("missing file")
)

func (a *app) home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(web.IndexHTML)
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	cwebp, dwebp := media.Tools()
	status := "ok"
	code := http.StatusOK
	if !cwebp || !dwebp {
		// The names stay in the logs. The public body only says ok or degraded.
		slog.Warn("webp tools missing", "cwebp", cwebp, "dwebp", dwebp)
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "service": "pixelbox"})
}

func (a *app) openAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(web.OpenAPI)
}

func (a *app) docs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(web.DocsHTML)
}

func (a *app) sample(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(web.SamplePNG)
}

func (a *app) favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(web.Favicon)
}

func (a *app) inspect(w http.ResponseWriter, r *http.Request) {
	data, declared, _, err := a.readBody(r, true)
	if err != nil {
		writeReadError(w, r, err, true)
		return
	}
	report, err := media.Inspect(r.Context(), data, declared)
	if err != nil {
		writeMediaError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (a *app) convert(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	data, _, isForm, err := a.readBody(r, false)
	if err != nil {
		writeReadError(w, r, err, false)
		return
	}
	if !isForm {
		problem.Write(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Send multipart/form-data with a file field.", "unsupported-media")
		return
	}
	opt, detail := parseConvertOptions(r)
	if detail != "" {
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", detail, "invalid-option")
		return
	}
	original := len(data)
	result, err := media.Convert(r.Context(), data, opt)
	if err != nil {
		writeMediaError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", result.MIME)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Image-Width", strconv.Itoa(result.Width))
	h.Set("X-Image-Height", strconv.Itoa(result.Height))
	h.Set("X-Original-Bytes", strconv.Itoa(original))
	h.Set("X-Output-Bytes", strconv.Itoa(len(result.Bytes)))
	h.Set("X-Processing-Ms", strconv.FormatInt(time.Since(start).Milliseconds(), 10))
	h.Set("Content-Disposition", `inline; filename="pixelbox.`+result.Format+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Bytes)
}

func (a *app) qr(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > a.cfg.MaxUpload {
		problem.Write(w, r, http.StatusRequestEntityTooLarge, "Payload Too Large", "The upload limit is 10 MB.", "payload-too-large")
		return
	}
	if contentType(r) != "application/json" {
		problem.Write(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", "Send the QR request as application/json.", "unsupported-media")
		return
	}
	r.Body = http.MaxBytesReader(nil, r.Body, a.cfg.MaxUpload)
	dec := json.NewDecoder(r.Body)
	var body struct {
		Text   string `json:"text"`
		Format string `json:"format"`
		Size   *int   `json:"size"`
		FG     string `json:"fg"`
		BG     string `json:"bg"`
	}
	if err := dec.Decode(&body); err != nil {
		if tooLarge(err) {
			problem.Write(w, r, http.StatusRequestEntityTooLarge, "Payload Too Large", "The upload limit is 10 MB.", "payload-too-large")
			return
		}
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "The request body is not valid JSON.", "bad-request")
		return
	}
	img, err := qrgen.Render(qrgen.Request{
		Text:   body.Text,
		Format: body.Format,
		Size:   body.Size,
		FG:     body.FG,
		BG:     body.BG,
	})
	if err != nil {
		var invalid *qrgen.ErrInvalid
		if errors.As(err, &invalid) {
			problem.Write(w, r, http.StatusBadRequest, "Bad Request", invalid.Detail, "invalid-option")
			return
		}
		slog.Error("qr", "err", err, "request_id", problem.RequestID(r.Context()))
		problem.Write(w, r, http.StatusInternalServerError, "Internal Server Error", "The QR code could not be created.", "internal-error")
		return
	}
	ext := img.Format
	w.Header().Set("Content-Type", img.MIME)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `inline; filename="qr.`+ext+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(img.Bytes)
}

func (a *app) readBody(r *http.Request, allowRaw bool) (data []byte, declared string, isForm bool, err error) {
	if r.ContentLength > a.cfg.MaxUpload {
		return nil, "", false, errUploadTooLarge
	}
	mt := contentType(r)
	if mt == "" {
		return nil, "", false, errUnsupported
	}
	r.Body = http.MaxBytesReader(nil, r.Body, a.cfg.MaxUpload)
	if mt == "multipart/form-data" {
		if err := r.ParseMultipartForm(a.cfg.MaxUpload); err != nil {
			if tooLarge(err) {
				return nil, "", true, errUploadTooLarge
			}
			return nil, "", true, errBadForm
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			return nil, "", true, errMissingFile
		}
		defer f.Close()
		data, err = io.ReadAll(f)
		if err != nil {
			if tooLarge(err) {
				return nil, "", true, errUploadTooLarge
			}
			return nil, "", true, err
		}
		return data, "", true, nil
	}
	if !allowRaw {
		return nil, "", false, errUnsupported
	}
	declared, ok := rawFormats[mt]
	if !ok {
		return nil, "", false, errUnsupported
	}
	data, err = io.ReadAll(r.Body)
	if err != nil {
		if tooLarge(err) {
			return nil, "", false, errUploadTooLarge
		}
		return nil, "", false, err
	}
	return data, declared, false, nil
}

func parseConvertOptions(r *http.Request) (media.Options, string) {
	format := strings.ToLower(strings.TrimSpace(r.FormValue("format")))
	if format != "" && format != "png" && format != "jpeg" && format != "webp" {
		return media.Options{}, "Format must be png, jpeg, or webp."
	}
	fit := strings.ToLower(strings.TrimSpace(r.FormValue("fit")))
	if fit == "" {
		fit = "inside"
	}
	if fit != "inside" && fit != "contain" && fit != "cover" {
		return media.Options{}, "Fit must be contain, cover, or inside."
	}
	width, err := parseDim(r.FormValue("width"))
	if err != nil {
		return media.Options{}, "Width must be an integer from 0 to 8192."
	}
	height, err := parseDim(r.FormValue("height"))
	if err != nil {
		return media.Options{}, "Height must be an integer from 0 to 8192."
	}
	quality, err := parseQuality(r.FormValue("quality"))
	if err != nil {
		return media.Options{}, "Quality must be an integer from 1 to 100."
	}
	if (fit == "contain" || fit == "cover") && (width == 0 || height == 0) {
		return media.Options{}, "Fit contain and cover need both width and height."
	}
	return media.Options{
		Format:  format,
		Width:   width,
		Height:  height,
		Fit:     fit,
		Quality: quality,
	}, ""
}

func parseDim(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > media.MaxSide {
		return 0, errors.New("dim")
	}
	return n, nil
}

func parseQuality(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 80, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, errors.New("quality")
	}
	return n, nil
}

func writeReadError(w http.ResponseWriter, r *http.Request, err error, inspect bool) {
	switch {
	case errors.Is(err, errUploadTooLarge):
		problem.Write(w, r, http.StatusRequestEntityTooLarge, "Payload Too Large", "The upload limit is 10 MB.", "payload-too-large")
	case errors.Is(err, errMissingFile):
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "Choose an image file in the file field.", "bad-request")
	case errors.Is(err, errBadForm):
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "The form body could not be read.", "bad-request")
	case errors.Is(err, errUnsupported):
		detail := "Send multipart/form-data with a file field."
		if inspect {
			detail = "Send multipart/form-data, or a raw body of type image/png, image/jpeg, image/webp, or image/gif."
		}
		problem.Write(w, r, http.StatusUnsupportedMediaType, "Unsupported Media Type", detail, "unsupported-media")
	default:
		slog.Error("read upload", "err", err, "request_id", problem.RequestID(r.Context()))
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "The upload could not be read.", "bad-request")
	}
}

func writeMediaError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, media.ErrToolMissing):
		slog.Error("media", "err", err, "request_id", problem.RequestID(r.Context()))
		problem.Write(w, r, http.StatusServiceUnavailable, "Service Unavailable", "WebP images cannot be processed right now.", "tool-missing")
	case errors.Is(err, media.ErrDimensions):
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "Image dimensions must be at most 8192 pixels per side and 20000000 pixels total.", "invalid-image")
	case errors.Is(err, media.ErrOption):
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "The convert options are not valid.", "invalid-option")
	case errors.Is(err, media.ErrInvalid):
		problem.Write(w, r, http.StatusBadRequest, "Bad Request", "The file is not a PNG, JPEG, GIF, or WebP image we can read.", "invalid-image")
	default:
		slog.Error("media", "err", err, "request_id", problem.RequestID(r.Context()))
		problem.Write(w, r, http.StatusInternalServerError, "Internal Server Error", "The image could not be processed.", "internal-error")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func tooLarge(err error) bool {
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "request body too large") || strings.Contains(msg, "message too large")
}
