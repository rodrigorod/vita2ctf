package mapper

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefault(t *testing.T) {
	m, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() unexpected error: %v", err)
	}
	cfg := m.Config()
	if cfg.Version == "" {
		t.Error("expected non-empty mapping version")
	}
	if len(cfg.Icons) < 10 {
		t.Errorf("expected comprehensive default icon rules, got %d", len(cfg.Icons))
	}
	if len(cfg.Sounds) == 0 {
		t.Error("expected sound rules in default mapping")
	}

	if id, ok := m.VitaIDForXMLTag("m_settings"); !ok || id != "settings" {
		t.Errorf("VitaIDForXMLTag(m_settings) = (%q, %v), want (\"settings\", true)", id, ok)
	}
}

func TestResolveWithFallbacksAndXMLTags(t *testing.T) {
	m, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() error: %v", err)
	}

	// Provide only settings (via XML tag) and video (via normalized ID).
	// Camera should fall back to video; calendar should fall back to settings.
	availableIcons := map[string]string{
		"m_settings": "/theme/icon_settings.png",
		"video":      "/theme/icon_video.png",
	}
	availableSounds := map[string]string{
		"decide": "/theme/decide.at9",
		"boot":   "/theme/bgm.at9",
	}

	res := m.Resolve(availableIcons, availableSounds)

	if len(res.MissingIcons) != 0 {
		t.Errorf("expected 0 missing icons because default_fallbacks includes settings, got %v", res.MissingIcons)
	}

	byTarget := make(map[string]ResolvedIcon)
	for _, ri := range res.Icons {
		byTarget[ri.Target.RCO+"/"+ri.Target.ResourceName] = ri
	}

	settingCat, ok := byTarget["topmenu_icon.rco/tex_setting"]
	if !ok {
		t.Fatalf("missing topmenu_icon.rco/tex_setting target")
	}
	if settingCat.UsedFallback || settingCat.SourcePath != "/theme/icon_settings.png" {
		t.Errorf("settings target unexpected: %+v", settingCat)
	}
	if settingCat.Target.Width != 64 || settingCat.Target.Height != 64 {
		t.Errorf("expected 64x64 category icon, got %dx%d", settingCat.Target.Width, settingCat.Target.Height)
	}

	photoCat, ok := byTarget["topmenu_icon.rco/tex_photo"]
	if !ok {
		t.Fatalf("missing topmenu_icon.rco/tex_photo target")
	}
	if !photoCat.UsedFallback || photoCat.ResolvedVitaID != "video" || photoCat.SourcePath != "/theme/icon_video.png" {
		t.Errorf("expected camera->video fallback, got %+v", photoCat)
	}

	if len(res.Sounds) != 2 {
		t.Errorf("expected 2 resolved sounds, got %d", len(res.Sounds))
	}
	if len(res.MissingSounds) != 3 {
		t.Errorf("expected 3 missing sounds, got %v", res.MissingSounds)
	}
}

func TestLoadFromFileOverride(t *testing.T) {
	dir := t.TempDir()
	customPath := filepath.Join(dir, "custom_mapping.json")
	content := `{
		"version": "custom-1",
		"default_fallbacks": [],
		"icons": [
			{
				"vita_id": "settings",
				"vita_xml_tags": ["m_settings"],
				"targets": [
					{
						"rco": "topmenu_icon.rco",
						"resource_name": "tex_setting",
						"width": 64,
						"height": 64,
						"category": "category"
					}
				]
			}
		],
		"sounds": []
	}`
	if err := os.WriteFile(customPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := Load(customPath)
	if err != nil {
		t.Fatalf("Load(customPath) error: %v", err)
	}
	if m.Config().Version != "custom-1" {
		t.Errorf("got version %q, want custom-1", m.Config().Version)
	}

	res := m.Resolve(map[string]string{}, nil)
	if len(res.MissingIcons) != 1 || res.MissingIcons[0] != "settings" {
		t.Errorf("expected missing settings icon, got %v", res.MissingIcons)
	}
}

func TestParseValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{"invalid json", `{not json`},
		{"no icons", `{"version":"1","icons":[]}`},
		{"empty vita_id", `{"icons":[{"vita_id":"","targets":[{"rco":"a.rco","resource_name":"x","width":64,"height":64}]}]}`},
		{"invalid dimensions", `{"icons":[{"vita_id":"settings","targets":[{"rco":"a.rco","resource_name":"x","width":0,"height":64}]}]}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.json)); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
