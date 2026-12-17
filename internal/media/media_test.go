package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os/exec"
	"testing"
)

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

func TestInspectPNG(t *testing.T) {
	data := solidPNG(t, 100, 50, color.NRGBA{R: 255, A: 255})
	report, err := Inspect(context.Background(), data, "png")
	if err != nil {
		t.Fatal(err)
	}
	if report.Format != "png" || report.Width != 100 || report.Height != 50 {
		t.Fatalf("%+v", report)
	}
	if report.AspectRatio != 2 {
		t.Fatalf("aspect %v", report.AspectRatio)
	}
	if report.Bytes != len(data) || len(report.SHA256) != 64 {
		t.Fatalf("%+v", report)
	}
	if len(report.Palette) != 1 || report.Palette[0] != "#ff0000" {
		t.Fatalf("palette %#v", report.Palette)
	}
}

func TestInspectRejectsMismatchAndBomb(t *testing.T) {
	data := solidPNG(t, 8, 8, color.NRGBA{G: 255, A: 255})
	if _, err := Inspect(context.Background(), data, "jpeg"); err == nil {
		t.Fatal("expected mismatch")
	}
	bomb := pngWithIHDR(t, 20000, 20000)
	_, err := Inspect(context.Background(), bomb, "png")
	if !errors.Is(err, ErrDimensions) {
		t.Fatalf("expected dimension error, got %v", err)
	}
}

func TestConvertFitModes(t *testing.T) {
	data := solidPNG(t, 100, 50, color.NRGBA{B: 255, A: 255})
	inside, err := Convert(context.Background(), data, Options{Format: "png", Width: 50, Height: 50, Fit: "inside"})
	if err != nil {
		t.Fatal(err)
	}
	if inside.Width != 50 || inside.Height != 25 || inside.MIME != "image/png" {
		t.Fatalf("%+v", inside)
	}
	decoded, err := png.Decode(bytes.NewReader(inside.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 50 || decoded.Bounds().Dy() != 25 {
		t.Fatalf("decoded %v", decoded.Bounds())
	}

	small := solidPNG(t, 10, 10, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	same, err := Convert(context.Background(), small, Options{Format: "png", Width: 50, Height: 50, Fit: "inside"})
	if err != nil {
		t.Fatal(err)
	}
	if same.Width != 10 || same.Height != 10 {
		t.Fatalf("inside upscaled: %dx%d", same.Width, same.Height)
	}

	contained, err := Convert(context.Background(), data, Options{Format: "jpeg", Width: 50, Height: 50, Fit: "contain", Quality: 80})
	if err != nil {
		t.Fatal(err)
	}
	if contained.Width != 50 || contained.Height != 50 || contained.MIME != "image/jpeg" {
		t.Fatalf("%+v", contained)
	}
	if _, err := jpeg.Decode(bytes.NewReader(contained.Bytes)); err != nil {
		t.Fatal(err)
	}

	covered, err := Convert(context.Background(), data, Options{Format: "png", Width: 40, Height: 40, Fit: "cover"})
	if err != nil {
		t.Fatal(err)
	}
	if covered.Width != 40 || covered.Height != 40 {
		t.Fatalf("%+v", covered)
	}
}

func TestConvertGIFDefaultsToPNG(t *testing.T) {
	pal := color.Palette{color.White, color.Black}
	img := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	report, err := Inspect(context.Background(), buf.Bytes(), "")
	if err != nil {
		t.Fatal(err)
	}
	if report.Format != "gif" {
		t.Fatalf("format %s", report.Format)
	}
	out, err := Convert(context.Background(), buf.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out.Format != "png" {
		t.Fatalf("format %s", out.Format)
	}
}

func TestWebPRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		t.Skip("cwebp not installed")
	}
	if _, err := exec.LookPath("dwebp"); err != nil {
		t.Skip("dwebp not installed")
	}
	data := solidPNG(t, 40, 20, color.NRGBA{R: 12, G: 80, B: 40, A: 255})
	out, err := Convert(context.Background(), data, Options{Format: "webp", Width: 20, Height: 10, Fit: "inside", Quality: 75})
	if err != nil {
		t.Fatal(err)
	}
	if out.MIME != "image/webp" || out.Width != 20 || out.Height != 10 {
		t.Fatalf("%+v", out)
	}
	if len(out.Bytes) < 12 || string(out.Bytes[:4]) != "RIFF" || string(out.Bytes[8:12]) != "WEBP" {
		t.Fatalf("not webp")
	}
	w, h, ok := webpDimensions(out.Bytes)
	if !ok || w != 20 || h != 10 {
		t.Fatalf("header %d %d %v", w, h, ok)
	}
	report, err := Inspect(context.Background(), out.Bytes, "webp")
	if err != nil {
		t.Fatal(err)
	}
	if report.Format != "webp" || report.Width != 20 || report.Height != 10 {
		t.Fatalf("%+v", report)
	}
}

func TestWebPDimensionCap(t *testing.T) {
	// VP8X canvas of 30000x10, which is over the side limit, with no pixel data.
	payload := make([]byte, 10)
	put24 := func(dst []byte, v int) {
		v--
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 16)
	}
	put24(payload[4:7], 30000)
	put24(payload[7:10], 10)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	chunk := append([]byte("VP8X"), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(chunk[4:8], uint32(len(payload)))
	chunk = append(chunk, payload...)
	riffSize := uint32(4 + len(chunk))
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], riffSize)
	buf.Write(size[:])
	buf.WriteString("WEBP")
	buf.Write(chunk)
	_, err := Inspect(context.Background(), buf.Bytes(), "webp")
	if !errors.Is(err, ErrDimensions) {
		t.Fatalf("expected dimension error, got %v", err)
	}
}

func pngWithIHDR(t *testing.T, w, h int) []byte {
	t.Helper()
	// Valid signature and IHDR, plus an empty IDAT so DecodeConfig can stop at the header.
	var b bytes.Buffer
	b.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(h))
	ihdr[8] = 8
	ihdr[9] = 2
	writeChunk(&b, "IHDR", ihdr)
	writeChunk(&b, "IDAT", []byte{})
	writeChunk(&b, "IEND", nil)
	return b.Bytes()
}

func writeChunk(b *bytes.Buffer, tag string, data []byte) {
	var lenb [4]byte
	binary.BigEndian.PutUint32(lenb[:], uint32(len(data)))
	b.Write(lenb[:])
	b.WriteString(tag)
	b.Write(data)
	sum := crc32.ChecksumIEEE(append([]byte(tag), data...))
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], sum)
	b.Write(c[:])
}
