package media

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/bmp"
	"golang.org/x/image/draw"
)

const (
	// PSPWallpaperWidth is the native PSP XMB wallpaper width in pixels.
	PSPWallpaperWidth = 480
	// PSPWallpaperHeight is the native PSP XMB wallpaper height in pixels.
	PSPWallpaperHeight = 272
	// PSPCategoryIconSize is the standard PSP XMB top-level category icon dimension (64x64).
	PSPCategoryIconSize = 64
	// PSPSubIconSize is the standard PSP XMB sub-menu icon dimension (48x48).
	PSPSubIconSize = 48
)

// LoadImage decodes a PNG, JPEG, or BMP image from disk.
func LoadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image %q: %w", path, err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %q: %w", path, err)
	}
	return img, nil
}

// ResizeNRGBA resizes src to width x height using CatmullRom interpolation,
// returning a 32-bit non-premultiplied RGBA image that preserves alpha transparency.
func ResizeNRGBA(src image.Image, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

// FlattenOpaque composites img onto a solid black background and returns an opaque *image.RGBA,
// suitable for 24-bit BMP output.
func FlattenOpaque(src image.Image) *image.RGBA {
	bounds := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Over)
	return dst
}

// WritePNG writes an image as a 32-bit RGBA PNG (converting to *image.NRGBA if needed).
func WritePNG(dstPath string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", dstPath, err)
	}

	nrgba, ok := img.(*image.NRGBA)
	if !ok {
		b := img.Bounds()
		nrgba = image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	}

	f, err := os.Create(dstPath)
	if err != nil {
		return fmt.Errorf("create PNG %q: %w", dstPath, err)
	}
	defer f.Close()

	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(f, nrgba); err != nil {
		return fmt.Errorf("encode PNG %q: %w", dstPath, err)
	}
	return nil
}

// WriteBMP24 writes an image as an uncompressed 24-bit RGB BMP compatible with PSP XMB.
func WriteBMP24(dstPath string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", dstPath, err)
	}

	opaque := FlattenOpaque(img)

	f, err := os.Create(dstPath)
	if err != nil {
		return fmt.Errorf("create BMP %q: %w", dstPath, err)
	}
	defer f.Close()

	if err := bmp.Encode(f, opaque); err != nil {
		return fmt.Errorf("encode BMP %q: %w", dstPath, err)
	}
	return nil
}

// ConvertIcon resizes a PS Vita icon (typically 128x128) to the requested PSP size (e.g. 64x64 or 48x48)
// and writes a 32-bit PNG with full alpha channel preservation.
func ConvertIcon(srcPath, dstPath string, width, height int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid icon dimensions %dx%d", width, height)
	}
	src, err := LoadImage(srcPath)
	if err != nil {
		return err
	}
	resized := ResizeNRGBA(src, width, height)
	return WritePNG(dstPath, resized)
}

// ConvertWallpaper resizes a PS Vita wallpaper (typically 960x544) to PSP 480x272
// and writes PNG and/or 24-bit BMP outputs depending on which paths are non-empty.
func ConvertWallpaper(srcPath, dstPNGPath, dstBMPPath string) error {
	src, err := LoadImage(srcPath)
	if err != nil {
		return err
	}
	resized := ResizeNRGBA(src, PSPWallpaperWidth, PSPWallpaperHeight)

	if dstPNGPath != "" {
		if err := WritePNG(dstPNGPath, resized); err != nil {
			return err
		}
	}
	if dstBMPPath != "" {
		if err := WriteBMP24(dstBMPPath, resized); err != nil {
			return err
		}
	}
	return nil
}

// GenerateMonthlyBMP builds a PSP 01-12.bmp (480x272 24-bit BMP) from one or more PS Vita backgrounds.
// When a single background is supplied, it is scaled directly to 480x272.
// When multiple Vita pages are supplied, the 480x272 canvas is composed of 12 vertical 40x272 monthly bands
// cycling across the provided background images.
func GenerateMonthlyBMP(bgPaths []string, dstPath string) error {
	if len(bgPaths) == 0 {
		return fmt.Errorf("no background images provided for 01-12.bmp")
	}

	if len(bgPaths) == 1 {
		return ConvertWallpaper(bgPaths[0], "", dstPath)
	}

	const months = 12
	const bandWidth = PSPWallpaperWidth / months // 40px per month

	// Cache decoded & band-scaled images by path to avoid redundant decoding when len(bgPaths) < 12.
	bandCache := make(map[string]*image.NRGBA, len(bgPaths))
	canvas := image.NewRGBA(image.Rect(0, 0, PSPWallpaperWidth, PSPWallpaperHeight))

	for m := 0; m < months; m++ {
		p := bgPaths[m%len(bgPaths)]
		band, ok := bandCache[p]
		if !ok {
			img, err := LoadImage(p)
			if err != nil {
				return fmt.Errorf("load background %q for month %02d: %w", p, m+1, err)
			}
			band = ResizeNRGBA(img, bandWidth, PSPWallpaperHeight)
			bandCache[p] = band
		}
		targetRect := image.Rect(m*bandWidth, 0, (m+1)*bandWidth, PSPWallpaperHeight)
		draw.Draw(canvas, targetRect, FlattenOpaque(band), image.Point{}, draw.Src)
	}

	return WriteBMP24(dstPath, canvas)
}
