// Package qrgen draws crisp PNG and SVG QR codes.
package qrgen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	// MinSize and MaxSize bound the output square, in pixels.
	MinSize = 128
	MaxSize = 1024
	// MaxRunes is the longest accepted text.
	MaxRunes = 2048
)

// ErrInvalid is a caller error with a message safe to show.
type ErrInvalid struct{ Detail string }

func (e *ErrInvalid) Error() string { return e.Detail }

// Request is the JSON body of POST /v1/qr.
// A nil Size means the default of 256.
type Request struct {
	Text   string
	Format string
	Size   *int
	FG     string
	BG     string
}

// Image is the encoded QR code.
type Image struct {
	Bytes  []byte
	MIME   string
	Format string
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// Render validates req and returns a PNG or SVG QR code.
func Render(req Request) (Image, error) {
	text := req.Text
	if strings.TrimSpace(text) == "" {
		return Image{}, &ErrInvalid{Detail: "Text is required."}
	}
	if utf8.RuneCountInString(text) > MaxRunes {
		return Image{}, &ErrInvalid{Detail: "Text must be 2048 characters or fewer."}
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "png"
	}
	if format != "png" && format != "svg" {
		return Image{}, &ErrInvalid{Detail: "Format must be png or svg."}
	}
	size := 256
	if req.Size != nil {
		size = *req.Size
	}
	if size < MinSize || size > MaxSize {
		return Image{}, &ErrInvalid{Detail: "Size must be between 128 and 1024."}
	}
	fgHex := req.FG
	if strings.TrimSpace(fgHex) == "" {
		fgHex = "#111111"
	}
	bgHex := req.BG
	if strings.TrimSpace(bgHex) == "" {
		bgHex = "#ffffff"
	}
	fg, fgNorm, err := parseHex(fgHex)
	if err != nil {
		return Image{}, &ErrInvalid{Detail: "Colors must be hex values like #111111 or #fff."}
	}
	bg, bgNorm, err := parseHex(bgHex)
	if err != nil {
		return Image{}, &ErrInvalid{Detail: "Colors must be hex values like #111111 or #fff."}
	}
	if fgNorm == bgNorm {
		return Image{}, &ErrInvalid{Detail: "Foreground and background colors must be different."}
	}

	code, err := qrcode.New(text, qrcode.Low)
	if err != nil {
		return Image{}, &ErrInvalid{Detail: "That text is too long to encode as a QR code."}
	}
	bm := code.Bitmap()
	if len(bm) == 0 {
		return Image{}, errors.New("empty qr bitmap")
	}

	var body []byte
	var mime string
	switch format {
	case "png":
		body, err = encodePNG(bm, size, fg, bg)
		mime = "image/png"
	default:
		body = encodeSVG(bm, size, fgNorm, bgNorm)
		mime = "image/svg+xml"
	}
	if err != nil {
		return Image{}, err
	}
	return Image{Bytes: body, MIME: mime, Format: format}, nil
}

func encodePNG(bm [][]bool, size int, fg, bg color.NRGBA) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	mod := len(bm)
	fgU := &image.Uniform{C: fg}
	for y := 0; y < mod; y++ {
		row := bm[y]
		y0 := y * size / mod
		y1 := (y + 1) * size / mod
		for x := 0; x < len(row); x++ {
			if !row[x] {
				continue
			}
			x0 := x * size / mod
			x1 := (x + 1) * size / mod
			draw.Draw(img, image.Rect(x0, y0, x1, y1), fgU, image.Point{}, draw.Src)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeSVG(bm [][]bool, size int, fg, bg string) []byte {
	mod := len(bm)
	var b strings.Builder
	b.Grow(mod * mod)
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, size, size, mod, mod)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="%s"/>`, mod, mod, bg)
	fmt.Fprintf(&b, `<path fill="%s" d="`, fg)
	for y := 0; y < mod; y++ {
		row := bm[y]
		for x := 0; x < len(row); x++ {
			if row[x] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return []byte(b.String())
}

func parseHex(s string) (color.NRGBA, string, error) {
	s = strings.TrimSpace(s)
	if !hexColor.MatchString(s) {
		return color.NRGBA{}, "", errors.New("hex")
	}
	raw := s[1:]
	if len(raw) == 3 {
		raw = string([]byte{raw[0], raw[0], raw[1], raw[1], raw[2], raw[2]})
	}
	n, err := strconv.ParseUint(raw, 16, 32)
	if err != nil {
		return color.NRGBA{}, "", err
	}
	c := color.NRGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}
	return c, fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B), nil
}
