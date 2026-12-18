package media

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
)

func TestEncodeAndDecodeGIMRoundTrip(t *testing.T) {
	for _, size := range []struct{ w, h int }{
		{64, 64},
		{48, 48},
		{50, 35}, // non-multiple of tile size (4x8) to test overscan padding
	} {
		src := image.NewNRGBA(image.Rect(0, 0, size.w, size.h))
		for y := 0; y < size.h; y++ {
			for x := 0; x < size.w; x++ {
				src.SetNRGBA(x, y, color.NRGBA{
					R: uint8((x * 5) % 256),
					G: uint8((y * 7) % 256),
					B: uint8((x + y) % 256),
					A: uint8((x*3 + 50) % 256),
				})
			}
		}

		gimBytes, err := EncodeGIM(src)
		if err != nil {
			t.Fatalf("EncodeGIM(%dx%d) error: %v", size.w, size.h, err)
		}

		decoded, err := DecodeGIM(gimBytes)
		if err != nil {
			t.Fatalf("DecodeGIM(%dx%d) error: %v", size.w, size.h, err)
		}

		if decoded.Bounds().Dx() != size.w || decoded.Bounds().Dy() != size.h {
			t.Fatalf("decoded size = %dx%d, want %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy(), size.w, size.h)
		}

		for y := 0; y < size.h; y++ {
			for x := 0; x < size.w; x++ {
				got := decoded.NRGBAAt(x, y)
				want := src.NRGBAAt(x, y)
				if got != want {
					t.Fatalf("pixel (%d,%d) in %dx%d GIM = %+v, want %+v", x, y, size.w, size.h, got, want)
				}
			}
		}
	}
}

func TestConvertPNGToGIMFile(t *testing.T) {
	dir := t.TempDir()
	srcPNG := filepath.Join(dir, "icon.png")
	dstGIM := filepath.Join(dir, "icon.gim")
	createSolidPNG(t, srcPNG, 64, 64, color.NRGBA{R: 100, G: 150, B: 200, A: 180})

	if err := ConvertPNGToGIM(srcPNG, dstGIM); err != nil {
		t.Fatalf("ConvertPNGToGIM() error: %v", err)
	}
}
