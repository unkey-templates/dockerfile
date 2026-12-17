package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// webpDimensions reads canvas size from a VP8, VP8L, or VP8X chunk.
// It does not decode pixels, so a tiny file that claims a huge canvas
// is rejected before dwebp runs.
func webpDimensions(b []byte) (int, int, bool) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	p := 12
	for p+8 <= len(b) {
		tag := string(b[p : p+4])
		sz := int(binary.LittleEndian.Uint32(b[p+4 : p+8]))
		if sz < 0 || p+8+sz > len(b) {
			return 0, 0, false
		}
		data := b[p+8 : p+8+sz]
		switch tag {
		case "VP8X":
			if len(data) < 10 {
				return 0, 0, false
			}
			w := 1 + int(data[4]) + int(data[5])<<8 + int(data[6])<<16
			h := 1 + int(data[7]) + int(data[8])<<8 + int(data[9])<<16
			return w, h, w > 0 && h > 0
		case "VP8 ":
			if len(data) < 10 || data[3] != 0x9d || data[4] != 0x01 || data[5] != 0x2a {
				return 0, 0, false
			}
			w := int(binary.LittleEndian.Uint16(data[6:8])) & 0x3fff
			h := int(binary.LittleEndian.Uint16(data[8:10])) & 0x3fff
			return w, h, w > 0 && h > 0
		case "VP8L":
			if len(data) < 5 || data[0] != 0x2f {
				return 0, 0, false
			}
			bits := binary.LittleEndian.Uint32(data[1:5])
			w := int(bits&0x3fff) + 1
			h := int((bits>>14)&0x3fff) + 1
			return w, h, true
		}
		p += 8 + sz
		if sz%2 == 1 {
			p++
		}
	}
	return 0, 0, false
}

func dwebp(ctx context.Context, data []byte) ([]byte, error) {
	if _, err := exec.LookPath("dwebp"); err != nil {
		return nil, fmt.Errorf("%w: dwebp is not on PATH", ErrToolMissing)
	}
	dir, err := os.MkdirTemp("", "pixelbox-dwebp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.webp")
	out := filepath.Join(dir, "out.png")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "dwebp", "-quiet", in, "-o", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: could not decode webp (%s)", ErrInvalid, trimErr(stderr.String()))
	}
	return os.ReadFile(out)
}

func cwebp(ctx context.Context, pngBytes []byte, quality int) ([]byte, error) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		return nil, fmt.Errorf("%w: cwebp is not on PATH", ErrToolMissing)
	}
	dir, err := os.MkdirTemp("", "pixelbox-cwebp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.png")
	out := filepath.Join(dir, "out.webp")
	if err := os.WriteFile(in, pngBytes, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "cwebp", "-quiet", "-q", fmt.Sprintf("%d", quality), "-m", "4", in, "-o", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("cwebp: %s", trimErr(stderr.String()))
	}
	return os.ReadFile(out)
}

func trimErr(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 240 {
		return s[:240]
	}
	return s
}
