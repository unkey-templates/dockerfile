package media

import (
	"fmt"
	"image"
	"math"
	"sort"
)

// Palette returns up to n dominant colors as #rrggbb, most frequent first.
// Ties break on the hex string so the result is stable.
func Palette(img image.Image, n int) []string {
	if img == nil || n <= 0 {
		return []string{}
	}
	b := img.Bounds()
	pixels := b.Dx() * b.Dy()
	if pixels <= 0 {
		return []string{}
	}
	step := 1
	if pixels > 250_000 {
		step = int(math.Sqrt(float64(pixels) / 250_000))
		if step < 1 {
			step = 1
		}
	}
	type acc struct {
		r, g, b, c uint64
	}
	buckets := map[uint16]*acc{}
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x8000 {
				continue
			}
			r8 := uint8((uint32(r16) * 0xffff / a16) >> 8)
			g8 := uint8((uint32(g16) * 0xffff / a16) >> 8)
			b8 := uint8((uint32(b16) * 0xffff / a16) >> 8)
			key := uint16(r8>>4)<<8 | uint16(g8>>4)<<4 | uint16(b8>>4)
			a := buckets[key]
			if a == nil {
				a = &acc{}
				buckets[key] = a
			}
			a.r += uint64(r8)
			a.g += uint64(g8)
			a.b += uint64(b8)
			a.c++
		}
	}
	type item struct {
		hex string
		c   uint64
	}
	items := make([]item, 0, len(buckets))
	for _, a := range buckets {
		if a.c == 0 {
			continue
		}
		items = append(items, item{
			hex: fmt.Sprintf("#%02x%02x%02x", a.r/a.c, a.g/a.c, a.b/a.c),
			c:   a.c,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].c != items[j].c {
			return items[i].c > items[j].c
		}
		return items[i].hex < items[j].hex
	})
	if len(items) > n {
		items = items[:n]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.hex
	}
	return out
}
