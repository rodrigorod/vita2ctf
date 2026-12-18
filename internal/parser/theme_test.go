package parser

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseThemeDirFixture(t *testing.T) {
	fixtureDir := filepath.Join("testdata", "sample_theme")
	theme, err := ParseThemeDir(fixtureDir)
	if err != nil {
		t.Fatalf("ParseThemeDir() unexpected error: %v", err)
	}

	if theme.FormatVer != "01.00" || theme.PackageVer != "0100" {
		t.Errorf("unexpected versions: format=%q package=%q", theme.FormatVer, theme.PackageVer)
	}
	if theme.Info.Title != "Neon Cyber Vita" {
		t.Errorf("got title %q, want %q", theme.Info.Title, "Neon Cyber Vita")
	}
	if theme.Info.Provider != "vita2ctf community" {
		t.Errorf("got provider %q, want %q", theme.Info.Provider, "vita2ctf community")
	}

	// Backgrounds (including normalized backslash path).
	if len(theme.Backgrounds) != 2 {
		t.Fatalf("got %d backgrounds, want 2", len(theme.Backgrounds))
	}
	if !strings.HasSuffix(theme.Backgrounds[0].ImagePath, filepath.Join("bg", "bg_01.png")) {
		t.Errorf("unexpected bg[0] path: %s", theme.Backgrounds[0].ImagePath)
	}
	if !theme.Backgrounds[0].FontShadow {
		t.Errorf("expected bg[0].FontShadow=true")
	}
	if !strings.HasSuffix(theme.Backgrounds[1].ImagePath, filepath.Join("bg", "bg_02.png")) {
		t.Errorf("unexpected bg[1] path: %s", theme.Backgrounds[1].ImagePath)
	}
	if theme.Backgrounds[1].FontColor.HexRGB() != "#102030" {
		t.Errorf("got bg[1] color %s, want #102030", theme.Backgrounds[1].FontColor.HexRGB())
	}

	// Icons (7 HomeProperty + 2 InfoBar).
	expectedIcons := []string{
		"m_browser", "m_camera", "m_music", "m_settings",
		"m_trophy", "m_video", "m_welcomePark",
		"m_noticeFilePath", "m_noNoticeFilePath",
	}
	for _, key := range expectedIcons {
		if theme.Icons[key] == "" {
			t.Errorf("expected icon %q to be parsed", key)
		}
	}

	// Colors.
	if theme.InfoBar.BarColor.HexRGB() != "#001122" {
		t.Errorf("got bar color %s, want #001122", theme.InfoBar.BarColor.HexRGB())
	}
	if theme.InfoBar.NoticeGlowColor.A != 0x80 {
		t.Errorf("got notice glow alpha 0x%02x, want 0x80", theme.InfoBar.NoticeGlowColor.A)
	}
	if theme.StartScreen.DateColor.HexRGB() != "#FFCC00" {
		t.Errorf("got start date color %s, want #FFCC00", theme.StartScreen.DateColor.HexRGB())
	}

	// Audio.
	if !strings.HasSuffix(theme.BGMPath, filepath.Join("audio", "bgm.at9")) {
		t.Errorf("unexpected BGMPath: %q", theme.BGMPath)
	}
	if len(theme.SFX) != 3 {
		t.Errorf("got %d SFX entries, want 3 (%+v)", len(theme.SFX), theme.SFX)
	}
}

func TestParseThemeXMLWithUTF8BOMAndTraversalGuard(t *testing.T) {
	bom := "\xEF\xBB\xBF"
	xmlData := bom + `<?xml version="1.0" encoding="utf-8"?>
<theme format-ver="01.00">
  <HomeProperty>
    <m_settings><m_iconFilePath>../../etc/passwd</m_iconFilePath></m_settings>
    <m_music><m_iconFilePath>music.png</m_iconFilePath></m_music>
  </HomeProperty>
</theme>`

	theme, err := ParseThemeXML(strings.NewReader(xmlData), "/tmp/theme")
	if err != nil {
		t.Fatalf("ParseThemeXML() unexpected error: %v", err)
	}
	if _, leaked := theme.Icons["m_settings"]; leaked {
		t.Errorf("directory traversal path should have been rejected, got %q", theme.Icons["m_settings"])
	}
	if !strings.HasSuffix(theme.Icons["m_music"], "music.png") {
		t.Errorf("expected valid music.png icon, got %q", theme.Icons["m_music"])
	}
}

func TestParseColor(t *testing.T) {
	tests := []struct {
		in      string
		wantHex string
		wantA   uint8
		wantErr bool
	}{
		{"ff112233", "#112233", 0xFF, false},
		{"80aabbcc", "#AABBCC", 0x80, false},
		{"#00ff00", "#00FF00", 0xFF, false},
		{"0x40123456", "#123456", 0x40, false},
		{"xyz", "", 0, true},
		{"1234", "", 0, true},
	}

	for _, tc := range tests {
		c, err := ParseColor(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseColor(%q): expected error, got nil", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseColor(%q): unexpected error: %v", tc.in, err)
			continue
		}
		if c.HexRGB() != tc.wantHex || c.A != tc.wantA {
			t.Errorf("ParseColor(%q) = (%s, A=0x%02x), want (%s, A=0x%02x)", tc.in, c.HexRGB(), c.A, tc.wantHex, tc.wantA)
		}
	}
}
