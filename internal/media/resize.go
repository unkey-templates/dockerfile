package media

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

// resize applies fit. Zero width and height returns src unchanged.
// contain and cover require both dimensions. inside never upscales.
func resize(src image.Image, width, height int, fit, format string) (image.Image, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, fmtErr(ErrInvalid, "image has no pixels")
	}
	if width == 0 && height == 0 {
		return src, nil
	}
	if width < 0 || height < 0 || width > MaxSide || height > MaxSide {
		return nil, fmtErr(ErrDimensions, "width and height must be from 0 to 8192")
	}
	switch fit {
	case "", "inside":
		nw, nh := insideSize(sw, sh, width, height)
		if nw == sw && nh == sh {
			return src, nil
		}
		return scale(src, nw, nh), nil
	case "contain":
		if width == 0 || height == 0 {
			return nil, fmtErr(ErrOption, "fit contain and cover need both width and height")
		}
		if err := checkPixels(width, height); err != nil {
			return nil, err
		}
		nw, nh := fittedSize(sw, sh, width, height, false)
		scaled := scale(src, nw, nh)
		return place(scaled, width, height, format), nil
	case "cover":
		if width == 0 || height == 0 {
			return nil, fmtErr(ErrOption, "fit contain and cover need both width and height")
		}
		if err := checkPixels(width, height); err != nil {
			return nil, err
		}
		nw, nh := fittedSize(sw, sh, width, height, true)
		scaled := scale(src, nw, nh)
		return cropCenter(scaled, width, height), nil
	default:
		return nil, fmtErr(ErrOption, "fit must be contain, cover, or inside")
	}
}

func insideSize(sw, sh, width, height int) (int, int) {
	scale := 1.0
	switch {
	case width > 0 && height > 0:
		scale = math.Min(float64(width)/float64(sw), float64(height)/float64(sh))
	case width > 0:
		scale = float64(width) / float64(sw)
	case height > 0:
		scale = float64(height) / float64(sh)
	}
	if scale > 1 {
		scale = 1
	}
	return atLeast1(int(math.Round(float64(sw) * scale))), atLeast1(int(math.Round(float64(sh) * scale)))
}

func fittedSize(sw, sh, width, height int, cover bool) (int, int) {
	ws := float64(width) / float64(sw)
	hs := float64(height) / float64(sh)
	scale := math.Min(ws, hs)
	if cover {
		scale = math.Max(ws, hs)
	}
	return atLeast1(int(math.Round(float64(sw) * scale))), atLeast1(int(math.Round(float64(sh) * scale)))
}

func scale(src image.Image, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func place(src image.Image, width, height int, format string) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	bg := color.NRGBA{0, 0, 0, 0}
	if format == "jpeg" {
		bg = color.NRGBA{255, 255, 255, 255}
	}
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	sb := src.Bounds()
	ox := (width - sb.Dx()) / 2
	oy := (height - sb.Dy()) / 2
	draw.Draw(dst, image.Rect(ox, oy, ox+sb.Dx(), oy+sb.Dy()), src, sb.Min, draw.Over)
	return dst
}

func cropCenter(src image.Image, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	sb := src.Bounds()
	ox := sb.Min.X + (sb.Dx()-width)/2
	oy := sb.Min.Y + (sb.Dy()-height)/2
	draw.Draw(dst, dst.Bounds(), src, image.Point{X: ox, Y: oy}, draw.Src)
	return dst
}

func flatten(src image.Image, bg color.Color) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

func atLeast1(v int) int {
	if v < 1 {
		return 1
	}
	return v
}
