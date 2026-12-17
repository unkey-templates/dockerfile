package qrgen

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func TestRenderPNGAndSVG(t *testing.T) {
	size := 256
	pngImg, err := Render(Request{Text: "https://unkey.com", Format: "png", Size: &size, FG: "#abc", BG: "#ffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if pngImg.MIME != "image/png" {
		t.Fatal(pngImg.MIME)
	}
	decoded, err := png.Decode(bytes.NewReader(pngImg.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 256 || decoded.Bounds().Dy() != 256 {
		t.Fatalf("bounds %v", decoded.Bounds())
	}

	svgImg, err := Render(Request{Text: "https://unkey.com", Format: "svg"})
	if err != nil {
		t.Fatal(err)
	}
	if svgImg.MIME != "image/svg+xml" || !strings.Contains(string(svgImg.Bytes), "<svg") {
		t.Fatalf("svg %s", svgImg.Bytes[:min(80, len(svgImg.Bytes))])
	}
	if !strings.Contains(string(svgImg.Bytes), `fill="#111111"`) {
		t.Fatal("missing default foreground")
	}
}

func TestRenderValidation(t *testing.T) {
	cases := []Request{
		{Text: "   "},
		{Text: strings.Repeat("a", MaxRunes+1)},
		{Text: "ok", Format: "gif"},
		{Text: "ok", Size: ptr(64)},
		{Text: "ok", Size: ptr(2048)},
		{Text: "ok", FG: "red"},
		{Text: "ok", FG: "#ffffff", BG: "#fff"},
	}
	for _, req := range cases {
		if _, err := Render(req); err == nil {
			t.Fatalf("expected error for %+v", req)
		}
	}
	text := strings.Repeat("a", MaxRunes)
	if _, err := Render(Request{Text: text, Format: "svg", Size: ptr(128)}); err != nil {
		t.Fatal(err)
	}
}

func ptr(n int) *int { return &n }
