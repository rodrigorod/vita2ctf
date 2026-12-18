package builder

import (
	"archive/zip"
	"context"
	"image"
	"image/color"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vita2ctf/vita2ctf/internal/media"
)

func TestPatchRCOXMLReplacesMatchingResources(t *testing.T) {
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "dump.xml")
	sampleXML := `<?xml version="1.0" encoding="utf-8"?>
<RcoFile>
  <MainTree name="topmenu_icon">
    <ImageTree>
      <Image name="tex_setting" src="dump_images/tex_setting.gim" format="gim"/>
      <Image name="tex_photo" src="dump_images/tex_photo.gim" format="gim"/>
      <Image name="tex_untouched" src="dump_images/tex_untouched.gim" format="gim"/>
    </ImageTree>
    <SoundTree>
      <Sound name="snd_decide" src="dump_sounds/snd_decide.vag"/>
    </SoundTree>
  </MainTree>
</RcoFile>`
	if err := os.WriteFile(xmlPath, []byte(sampleXML), 0o644); err != nil {
		t.Fatal(err)
	}

	imgCount, sndCount, err := PatchRCOXML(
		xmlPath,
		map[string]string{
			"tex_setting": "/work/gim/tex_setting.gim",
			"TEX_PHOTO":   "/work/gim/tex_photo.gim",
		},
		map[string]string{
			"snd_decide": "/work/sounds/snd_decide.vag",
		},
	)
	if err != nil {
		t.Fatalf("PatchRCOXML() error: %v", err)
	}
	if imgCount != 2 || sndCount != 1 {
		t.Errorf("got counts (img=%d, snd=%d), want (2, 1)", imgCount, sndCount)
	}

	patchedBytes, err := os.ReadFile(xmlPath)
	if err != nil {
		t.Fatal(err)
	}
	patched := string(patchedBytes)
	for _, mustContain := range []string{
		`/work/gim/tex_setting.gim`,
		`/work/gim/tex_photo.gim`,
		`dump_images/tex_untouched.gim`,
		`/work/sounds/snd_decide.vag`,
	} {
		if !strings.Contains(patched, mustContain) {
			t.Errorf("patched XML missing %q:\n%s", mustContain, patched)
		}
	}
}

func TestPipelineAssetsOnlyEndToEnd(t *testing.T) {
	root := t.TempDir()
	themeDir := filepath.Join(root, "vita_theme")
	outDir := filepath.Join(root, "psp_assets")

	// Build a minimal synthetic PS Vita theme fixture with real PNGs.
	writePNG := func(rel string, w, h int, c color.NRGBA) {
		p := filepath.Join(themeDir, rel)
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
		if err := media.WritePNG(p, img); err != nil {
			t.Fatalf("writePNG(%s): %v", rel, err)
		}
	}

	writePNG("bg/bg_01.png", 960, 544, color.NRGBA{R: 30, G: 60, B: 120, A: 255})
	writePNG("bg/bg_02.png", 960, 544, color.NRGBA{R: 120, G: 30, B: 60, A: 255})
	writePNG("icons/settings.png", 128, 128, color.NRGBA{R: 255, G: 255, B: 255, A: 220})
	writePNG("icons/camera.png", 128, 128, color.NRGBA{R: 20, G: 200, B: 100, A: 200})

	themeXML := `<?xml version="1.0" encoding="utf-8"?>
<theme format-ver="01.00" package="0100">
  <HomeProperty>
    <m_bgParam>
      <BackgroundParam><m_imageFilePath>bg/bg_01.png</m_imageFilePath></BackgroundParam>
      <BackgroundParam><m_imageFilePath>bg/bg_02.png</m_imageFilePath></BackgroundParam>
    </m_bgParam>
    <m_settings><m_iconFilePath>icons/settings.png</m_iconFilePath></m_settings>
    <m_camera><m_iconFilePath>icons/camera.png</m_iconFilePath></m_camera>
  </HomeProperty>
  <InfomationProperty>
    <m_title><m_default>Test Vita Theme</m_default></m_title>
    <m_provider><m_default>UnitTest</m_default></m_provider>
  </InfomationProperty>
</theme>`
	if err := os.WriteFile(filepath.Join(themeDir, "theme.xml"), []byte(themeXML), 0o644); err != nil {
		t.Fatal(err)
	}

	silentLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := New(Options{
		InputDir:           themeDir,
		OutputPath:         outDir,
		AssetsOnly:         true,
		GenerateMonthlyBMP: true,
		Logger:             silentLog,
	})

	report, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("Pipeline.Run(--assets-only) error: %v", err)
	}

	if report.ThemeTitle != "Test Vita Theme" {
		t.Errorf("got title %q, want Test Vita Theme", report.ThemeTitle)
	}
	if len(report.WallpapersPNG) != 2 || len(report.WallpapersBMP) != 2 {
		t.Errorf("expected 2 PNG and 2 BMP wallpapers, got %d / %d", len(report.WallpapersPNG), len(report.WallpapersBMP))
	}
	if !fileExists(report.MonthlyBMPPath) {
		t.Errorf("expected 01-12.bmp to exist at %q", report.MonthlyBMPPath)
	}
	if len(report.Icons) == 0 {
		t.Fatal("expected converted icons in report")
	}
	if !fileExists(filepath.Join(outDir, "manifest.json")) {
		t.Errorf("expected manifest.json in output directory")
	}
	// Verify a 42x42 category icon and a 32x32 sub-icon actually exist on disk.
	catIcon := filepath.Join(outDir, "icons", "topmenu_icon", "AJ.png")
	subIcon := filepath.Join(outDir, "icons", "topmenu_plugin", "tex_parental.png")
	for _, check := range []struct {
		path string
		size int
	}{
		{catIcon, 42},
		{subIcon, 32},
	} {
		img, err := media.LoadImage(check.path)
		if err != nil {
			t.Fatalf("expected converted icon %s: %v", check.path, err)
		}
		if img.Bounds().Dx() != check.size || img.Bounds().Dy() != check.size {
			t.Errorf("%s size = %dx%d, want %dx%d", check.path, img.Bounds().Dx(), img.Bounds().Dy(), check.size, check.size)
		}
	}
}

func TestPipelineZipInputAssetsOnly(t *testing.T) {
	root := t.TempDir()
	zipPath := filepath.Join(root, "nested_theme.zip")
	outDir := filepath.Join(root, "out_zip")

	// Create a valid PNG on disk first so we can embed real bytes in the zip.
	tmpPNG := filepath.Join(root, "icon.png")
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	if err := media.WritePNG(tmpPNG, img); err != nil {
		t.Fatal(err)
	}
	pngBytes, err := os.ReadFile(tmpPNG)
	if err != nil {
		t.Fatal(err)
	}

	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	addEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	addEntry("my_theme/theme.xml", []byte(`<?xml version="1.0" encoding="utf-8"?>
<theme format-ver="01.00">
  <HomeProperty>
    <m_bgParam><BackgroundParam><m_imageFilePath>bg.png</m_imageFilePath></BackgroundParam></m_bgParam>
    <m_settings><m_iconFilePath>settings.png</m_iconFilePath></m_settings>
  </HomeProperty>
  <InfomationProperty><m_title><m_default>Zip Theme</m_default></m_title></InfomationProperty>
</theme>`))
	addEntry("my_theme/bg.png", pngBytes)
	addEntry("my_theme/settings.png", pngBytes)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = zf.Close()

	report, err := New(Options{
		InputDir:           zipPath,
		OutputPath:         outDir,
		AssetsOnly:         true,
		GenerateMonthlyBMP: true,
		Logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}).Run(context.Background())
	if err != nil {
		t.Fatalf("Pipeline.Run(zip) error: %v", err)
	}
	if report.ThemeTitle != "Zip Theme" {
		t.Errorf("got title %q, want Zip Theme", report.ThemeTitle)
	}
	if !fileExists(filepath.Join(outDir, "icons", "topmenu_icon", "AJ.png")) {
		t.Errorf("expected AJ.png from zip theme")
	}
}
