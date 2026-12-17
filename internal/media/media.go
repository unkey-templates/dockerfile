// Package media inspects and converts PNG, JPEG, GIF, and WebP images.
// WebP goes through the libwebp CLI tools so the Go binary can stay static.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os/exec"
)

const (
	// MaxSide is the largest accepted width or height, in pixels.
	MaxSide = 8192
	// MaxPixels caps decoded and output images.
	MaxPixels = 20_000_000
)

var (
	// ErrInvalid means the bytes are not a readable image.
	ErrInvalid = errors.New("invalid image")
	// ErrDimensions means the canvas exceeds MaxSide or MaxPixels.
	ErrDimensions = errors.New("dimensions")
	// ErrToolMissing means cwebp or dwebp is not on PATH.
	ErrToolMissing = errors.New("tool missing")
	// ErrOption means a convert option is inconsistent.
	ErrOption = errors.New("bad option")
)

// Report is the JSON body of POST /v1/images/inspect.
type Report struct {
	Format      string   `json:"format"`
	Width       int      `json:"width"`
	Height      int      `json:"height"`
	AspectRatio float64  `json:"aspectRatio"`
	Bytes       int      `json:"bytes"`
	SHA256      string   `json:"sha256"`
	Palette     []string `json:"palette"`
}

// Options controls POST /v1/images/convert.
// Format empty keeps the source format (GIF becomes PNG).
// Fit is inside, contain, or cover. Quality 0 defaults to 80.
type Options struct {
	Format  string
	Width   int
	Height  int
	Fit     string
	Quality int
}

// Result is an encoded image plus the size callers put in response headers.
type Result struct {
	Bytes  []byte
	Format string
	MIME   string
	Width  int
	Height int
}

// Tools reports whether the libwebp CLIs are on PATH.
func Tools() (cwebp, dwebp bool) {
	_, errC := exec.LookPath("cwebp")
	_, errD := exec.LookPath("dwebp")
	return errC == nil, errD == nil
}

// Inspect decodes data and returns format, geometry, digest, and palette.
// declared is the format implied by a raw Content-Type (png, jpeg, gif, webp),
// or empty for multipart uploads.
func Inspect(ctx context.Context, data []byte, declared string) (Report, error) {
	img, format, err := decode(ctx, data, declared)
	if err != nil {
		return Report{}, err
	}
	b := img.Bounds()
	palette := Palette(img, 5)
	if palette == nil {
		palette = []string{}
	}
	sum := sha256.Sum256(data)
	return Report{
		Format:      format,
		Width:       b.Dx(),
		Height:      b.Dy(),
		AspectRatio: aspect(b.Dx(), b.Dy()),
		Bytes:       len(data),
		SHA256:      hex.EncodeToString(sum[:]),
		Palette:     palette,
	}, nil
}

// Convert resizes and encodes data.
func Convert(ctx context.Context, data []byte, opt Options) (Result, error) {
	img, srcFormat, err := decode(ctx, data, "")
	if err != nil {
		return Result{}, err
	}
	format := opt.Format
	if format == "" {
		format = srcFormat
		if format == "gif" {
			format = "png"
		}
	}
	switch format {
	case "png", "jpeg", "webp":
	default:
		return Result{}, fmtErr(ErrOption, "format must be png, jpeg, or webp")
	}
	quality := opt.Quality
	if quality == 0 {
		quality = 80
	}
	if quality < 1 || quality > 100 {
		return Result{}, fmtErr(ErrOption, "quality must be from 1 to 100")
	}
	fit := opt.Fit
	if fit == "" {
		fit = "inside"
	}
	resized, err := resize(img, opt.Width, opt.Height, fit, format)
	if err != nil {
		return Result{}, err
	}
	if err := checkPixels(resized.Bounds().Dx(), resized.Bounds().Dy()); err != nil {
		return Result{}, err
	}
	encoded, err := encode(ctx, resized, format, quality)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Bytes:  encoded,
		Format: format,
		MIME:   mimeOf(format),
		Width:  resized.Bounds().Dx(),
		Height: resized.Bounds().Dy(),
	}, nil
}

func decode(ctx context.Context, data []byte, declared string) (image.Image, string, error) {
	if len(data) == 0 {
		return nil, "", fmtErr(ErrInvalid, "empty file")
	}
	sniffed := sniff(data)
	if declared != "" && sniffed != "" && declared != sniffed {
		return nil, "", fmtErr(ErrInvalid, "content type does not match the image")
	}
	format := sniffed
	if format == "" {
		format = declared
	}
	if format == "webp" || (format == "" && sniff(data) == "webp") {
		return decodeWebP(ctx, data)
	}
	if format == "" {
		return nil, "", fmtErr(ErrInvalid, "unsupported image")
	}
	cfg, name, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmtErr(ErrInvalid, "unsupported image")
	}
	if err := checkPixels(cfg.Width, cfg.Height); err != nil {
		return nil, "", err
	}
	img, name, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmtErr(ErrInvalid, "unsupported image")
	}
	if format != "" && name != format {
		return nil, "", fmtErr(ErrInvalid, "content type does not match the image")
	}
	return img, name, nil
}

func decodeWebP(ctx context.Context, data []byte) (image.Image, string, error) {
	w, h, ok := webpDimensions(data)
	if !ok {
		return nil, "", fmtErr(ErrInvalid, "unreadable webp")
	}
	if err := checkPixels(w, h); err != nil {
		return nil, "", err
	}
	pngBytes, err := dwebp(ctx, data)
	if err != nil {
		return nil, "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, "", fmtErr(ErrInvalid, "unreadable webp")
	}
	if err := checkPixels(cfg.Width, cfg.Height); err != nil {
		return nil, "", err
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, "", fmtErr(ErrInvalid, "unreadable webp")
	}
	return img, "webp", nil
}

func encode(ctx context.Context, img image.Image, format string, quality int) ([]byte, error) {
	switch format {
	case "jpeg":
		flat := flatten(img, color.White)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, flat, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	case "png":
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	case "webp":
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		return cwebp(ctx, buf.Bytes(), quality)
	default:
		return nil, fmtErr(ErrOption, "format must be png, jpeg, or webp")
	}
}

func sniff(b []byte) string {
	if len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "webp"
	}
	if len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "png"
	}
	if len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return "jpeg"
	}
	if len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a") {
		return "gif"
	}
	return ""
}

func checkPixels(w, h int) error {
	if w <= 0 || h <= 0 {
		return fmtErr(ErrInvalid, "image has no pixels")
	}
	if w > MaxSide || h > MaxSide || h > MaxPixels/w {
		return fmtErr(ErrDimensions, "image dimensions exceed 8192 pixels per side or 20000000 pixels")
	}
	return nil
}

func aspect(w, h int) float64 {
	if h == 0 {
		return 0
	}
	return math.Round((float64(w)/float64(h))*10000) / 10000
}

func mimeOf(format string) string {
	switch format {
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func fmtErr(sentinel error, msg string) error {
	return fmt.Errorf("%w: %s", sentinel, msg)
}
