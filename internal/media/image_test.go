package media

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func createSolidPNG(t *testing.T, path string, w, h int, c color.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	if err := WritePNG(path, img); err != nil {
		t.Fatalf("createSolidPNG(%s): %v", path, err)
	}
}

func TestConvertIconPreservesAlphaAndDimensions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "vita_icon.png")
	dst64 := filepath.Join(dir, "icon_64.png")
	dst48 := filepath.Join(dir, "icon_48.png")

	// Create 128x128 icon with semi-transparent pixels and transparent corners.
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 16; y < 112; y++ {
		for x := 16; x < 112; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 180, B: 255, A: 200})
		}
	}
	if err := WritePNG(src, img); err != nil {
		t.Fatal(err)
	}

	if err := ConvertIcon(src, dst64, PSPCategoryIconSize, PSPCategoryIconSize); err != nil {
		t.Fatalf("ConvertIcon(64x64) error: %v", err)
	}
	if err := ConvertIcon(src, dst48, PSPSubIconSize, PSPSubIconSize); err != nil {
		t.Fatalf("ConvertIcon(48x48) error: %v", err)
	}

	for _, check := range []struct {
		path string
		size int
	}{
		{dst64, 64},
		{dst48, 48},
	} {
		f, err := os.Open(check.path)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", check.path, err)
		}
		b := decoded.Bounds()
		if b.Dx() != check.size || b.Dy() != check.size {
			t.Errorf("%s dimensions = %dx%d, want %dx%d", check.path, b.Dx(), b.Dy(), check.size, check.size)
		}
		// Corner should remain transparent.
		_, _, _, cornerA := decoded.At(0, 0).RGBA()
		if cornerA != 0 {
			t.Errorf("%s corner alpha = %d, want 0", check.path, cornerA)
		}
		// Center should preserve semi-transparency.
		_, _, _, centerA := decoded.At(check.size/2, check.size/2).RGBA()
		if centerA == 0 || centerA == 0xFFFF {
			t.Errorf("%s center alpha = %d, expected semi-transparent", check.path, centerA)
		}
	}
}

func TestConvertWallpaperAndMonthlyBMP(t *testing.T) {
	dir := t.TempDir()
	bg1 := filepath.Join(dir, "bg_01.png")
	bg2 := filepath.Join(dir, "bg_02.png")
	createSolidPNG(t, bg1, 960, 544, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	createSolidPNG(t, bg2, 960, 544, color.NRGBA{R: 0, G: 0, B: 255, A: 255})

	outPNG := filepath.Join(dir, "out", "bg_01.png")
	outBMP := filepath.Join(dir, "out", "bg_01.bmp")
	if err := ConvertWallpaper(bg1, outPNG, outBMP); err != nil {
		t.Fatalf("ConvertWallpaper error: %v", err)
	}

	img, err := LoadImage(outPNG)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != PSPWallpaperWidth || img.Bounds().Dy() != PSPWallpaperHeight {
		t.Errorf("wallpaper PNG size = %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), PSPWallpaperWidth, PSPWallpaperHeight)
	}

	// Verify 24-bit BMP DIB header on single wallpaper and multi-page 01-12.bmp.
	monthlyBMP := filepath.Join(dir, "out", "01-12.bmp")
	if err := GenerateMonthlyBMP([]string{bg1, bg2}, monthlyBMP); err != nil {
		t.Fatalf("GenerateMonthlyBMP error: %v", err)
	}

	raw, err := os.ReadFile(monthlyBMP)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 54 || string(raw[0:2]) != "BM" {
		t.Fatalf("01-12.bmp missing BM header")
	}
	width := int32(binary.LittleEndian.Uint32(raw[18:22]))
	height := int32(binary.LittleEndian.Uint32(raw[22:26]))
	bpp := binary.LittleEndian.Uint16(raw[28:30])
	if width != PSPWallpaperWidth || height != PSPWallpaperHeight {
		t.Errorf("01-12.bmp dimensions = %dx%d, want 480x272", width, height)
	}
	if bpp != 24 {
		t.Errorf("01-12.bmp bit depth = %d, want 24", bpp)
	}

	// Verify month 1 band (x=10) is red and month 2 band (x=50) is blue.
	decodedMonthly, err := LoadImage(monthlyBMP)
	if err != nil {
		t.Fatal(err)
	}
	r1, _, b1, _ := decodedMonthly.At(10, 100).RGBA()
	r2, _, b2, _ := decodedMonthly.At(50, 100).RGBA()
	if r1 < 0xF000 || b1 > 0x1000 {
		t.Errorf("month 1 pixel expected red, got R=%d B=%d", r1, b1)
	}
	if b2 < 0xF000 || r2 > 0x1000 {
		t.Errorf("month 2 pixel expected blue, got R=%d B=%d", r2, b2)
	}
}
