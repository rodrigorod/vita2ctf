package builder

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/vita2ctf/vita2ctf/internal/media"
)

func TestPackNativeCTFRoundTrip(t *testing.T) {
	dir := t.TempDir()
	stageDir := filepath.Join(dir, "stage")
	resDir := filepath.Join(stageDir, "vsh", "resource")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}

	fakeRCO := []byte("PRF0-FAKE-RCO-PAYLOAD-FOR-TEST")
	fakeBMP := []byte("BM-FAKE-01-12-BMP-DATA")
	if err := os.WriteFile(filepath.Join(resDir, "topmenu_icon.rco"), fakeRCO, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "01-12.bmp"), fakeBMP, 0o644); err != nil {
		t.Fatal(err)
	}

	previewPath := filepath.Join(dir, "preview.png")
	img := image.NewNRGBA(image.Rect(0, 0, 480, 272))
	for y := 0; y < 272; y++ {
		for x := 0; x < 480; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	if err := media.WritePNG(previewPath, img); err != nil {
		t.Fatal(err)
	}

	outCTF := filepath.Join(dir, "out", "my_theme.ctf")
	packed, err := PackNativeCTF(CTFPackOptions{
		StageDir:        stageDir,
		OutputPath:      outCTF,
		FirmwareVersion: "661",
		ThemeTitle:      "Neon Vita Theme",
		PreviewImage:    previewPath,
	})
	if err != nil {
		t.Fatalf("PackNativeCTF() error: %v", err)
	}
	if packed.Magic != CXMBMagic661 {
		t.Errorf("got magic 0x%08X, want 0x%08X", packed.Magic, CXMBMagic661)
	}
	if packed.FileCount != 2 {
		t.Fatalf("got fileCount=%d, want 2", packed.FileCount)
	}

	// Verify CXMB loader round-trip parsing and SHA-1 signature check.
	parsed, err := ReadCTFInfo(outCTF)
	if err != nil {
		t.Fatalf("ReadCTFInfo() error: %v", err)
	}
	if parsed.Magic != CXMBMagic661 || parsed.FileCount != 2 {
		t.Errorf("unexpected parsed CTF info: %+v", parsed)
	}

	raw, err := os.ReadFile(outCTF)
	if err != nil {
		t.Fatal(err)
	}

	byName := make(map[string][]byte)
	for _, e := range parsed.Entries {
		byName[e.Name] = raw[e.Start : e.Start+e.Size]
	}

	if !bytes.Equal(byName["/vsh/resource/topmenu_icon.rco"], fakeRCO) {
		t.Errorf("extracted topmenu_icon.rco mismatch")
	}
	if !bytes.Equal(byName["/vsh/resource/01-12.bmp"], fakeBMP) {
		t.Errorf("extracted 01-12.bmp mismatch")
	}
}
