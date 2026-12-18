package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/vita2ctf/vita2ctf/internal/media"
)

func TestCLIConvertAssetsOnly(t *testing.T) {
	root := t.TempDir()
	themeDir := filepath.Join(root, "theme")
	outDir := filepath.Join(root, "out")

	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 120, B: 240, A: 255})
		}
	}
	if err := media.WritePNG(filepath.Join(themeDir, "settings.png"), img); err != nil {
		t.Fatal(err)
	}
	bg := image.NewNRGBA(image.Rect(0, 0, 960, 544))
	if err := media.WritePNG(filepath.Join(themeDir, "bg.png"), bg); err != nil {
		t.Fatal(err)
	}

	themeXML := `<?xml version="1.0" encoding="utf-8"?>
<theme format-ver="01.00">
  <HomeProperty>
    <m_bgParam><BackgroundParam><m_imageFilePath>bg.png</m_imageFilePath></BackgroundParam></m_bgParam>
    <m_settings><m_iconFilePath>settings.png</m_iconFilePath></m_settings>
  </HomeProperty>
  <InfomationProperty>
    <m_title><m_default>CLI Smoke Test</m_default></m_title>
  </InfomationProperty>
</theme>`
	if err := os.WriteFile(filepath.Join(themeDir, "theme.xml"), []byte(themeXML), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd()
	cmd.SetArgs([]string{"convert", "-i", themeDir, "-o", outDir, "--assets-only"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("CLI convert --assets-only failed: %v", err)
	}

	for _, rel := range []string{
		"manifest.json",
		filepath.Join("wallpapers", "01-12.bmp"),
		filepath.Join("icons", "topmenu_icon", "tex_setting.png"),
	} {
		if _, err := os.Stat(filepath.Join(outDir, rel)); err != nil {
			t.Errorf("expected output file %s: %v", rel, err)
		}
	}
}
