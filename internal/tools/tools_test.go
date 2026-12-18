package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDiscoverLocalToolsDirectory(t *testing.T) {
	toolsDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}

	for _, name := range []string{"rcomage" + ext, "GimConv" + ext, "ctftool" + ext} {
		p := filepath.Join(toolsDir, name)
		if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	reg := Discover(toolsDir)
	if err := reg.ValidateCTFBuild(); err != nil {
		t.Fatalf("ValidateCTFBuild() unexpected error: %v", err)
	}
	if !strings.Contains(reg.Statuses[ToolRCOmage].Source, "local") {
		t.Errorf("expected local source for rcomage, got %q", reg.Statuses[ToolRCOmage].Source)
	}
}

func TestValidateCTFBuildReportsMissingTools(t *testing.T) {
	reg := &Registry{
		Statuses: make(map[ToolID]ToolStatus),
	}
	for _, spec := range DefaultSpecs() {
		reg.Statuses[spec.ID] = ToolStatus{Spec: spec, Found: false}
	}

	err := reg.ValidateCTFBuild()
	if err == nil {
		t.Fatal("expected error when PSP tools are missing")
	}
	for _, want := range []string{"RCOmage", "--assets-only"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("expected error message to mention %q, got:\n%s", want, err.Error())
		}
	}

	if err := reg.ValidateAudio(); err == nil {
		t.Fatal("expected error when audio tools are missing")
	}
}
