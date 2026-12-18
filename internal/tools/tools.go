package tools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ToolID uniquely identifies an external CLI dependency.
type ToolID string

const (
	ToolRCOmage   ToolID = "rcomage"
	ToolGimConv   ToolID = "gimconv"
	ToolCTFTool   ToolID = "ctftool"
	ToolVgmstream ToolID = "vgmstream-cli"
	ToolAt9Tool   ToolID = "at9tool"
	ToolWav2Vag   ToolID = "wav2vag"
)

// ToolSpec describes how to locate an external executable and explain how to install it.
type ToolSpec struct {
	ID              ToolID
	DisplayName     string
	Candidates      []string
	Category        string // "psp" or "audio"
	RequiredFor     string
	DownloadHint    string
	HasBuiltinFallb bool
	BuiltinNote     string
}

// ToolStatus reports the discovery result for a single external tool.
type ToolStatus struct {
	Spec   ToolSpec
	Found  bool
	Path   string
	Source string // "local (./tools)" or "PATH"
}

// Registry contains the detected status of all external tools used by vita2ctf.
type Registry struct {
	SearchDirs []string
	Statuses   map[ToolID]ToolStatus
	Ordered    []ToolStatus
}

// DefaultSpecs returns the full list of external tools supported by vita2ctf.
func DefaultSpecs() []ToolSpec {
	return []ToolSpec{
		{
			ID:           ToolRCOmage,
			DisplayName:  "RCOmage",
			Candidates:   []string{"rcomage", "RCOmage"},
			Category:     "psp",
			RequiredFor:  "Decompiling/recompiling PSP .rco files (and built-in WAV -> VAG encoding via vagenc)",
			DownloadHint: "Run './install-tools.sh' (Linux) or '.\\install-tools.ps1' (Windows) to install RCOMage into ./tools/.",
		},
		{
			ID:              ToolGimConv,
			DisplayName:     "GimConv",
			Candidates:      []string{"GimConv", "gimconv"},
			Category:        "psp",
			RequiredFor:     "Optional external PNG -> .gim converter (vita2ctf includes a native Go PSP GIM encoder)",
			DownloadHint:    "Optional: vita2ctf encodes PSP RGBA8888 .gim textures natively (works on Linux/Windows/macOS without Wine).",
			HasBuiltinFallb: true,
			BuiltinNote:     "built-in native Go PSP RGBA8888 GIM encoder",
		},
		{
			ID:              ToolCTFTool,
			DisplayName:     "ctftool",
			Candidates:      []string{"ctftool", "ctf_tool", "ctftool_gui"},
			Category:        "psp",
			RequiredFor:     "Optional external .ctf packer (vita2ctf includes a native Go CXMB 6.60/6.61 packer)",
			DownloadHint:    "Optional: vita2ctf packs 6.60/6.61 .ctf natively. Place ctftool(.exe) in ./tools/ only if you want to override it.",
			HasBuiltinFallb: true,
			BuiltinNote:     "built-in native Go CXMB 6.60/6.61 CTF packer",
		},
		{
			ID:           ToolVgmstream,
			DisplayName:  "vgmstream-cli",
			Candidates:   []string{"vgmstream-cli", "vgmstream"},
			Category:     "audio",
			RequiredFor:  "Decoding PS Vita .at9 audio to .wav (preferred over at9tool)",
			DownloadHint: "Run './install-tools.sh' (Linux) or '.\\install-tools.ps1' (Windows), or download from https://github.com/vgmstream/vgmstream/releases.",
		},
		{
			ID:           ToolAt9Tool,
			DisplayName:  "at9tool",
			Candidates:   []string{"at9tool", "PSVita-at9tool"},
			Category:     "audio",
			RequiredFor:  "Alternative decoder for PS Vita .at9 audio to .wav",
			DownloadHint: "Optional if vgmstream-cli is installed.",
		},
		{
			ID:              ToolWav2Vag,
			DisplayName:     "wav2vag",
			Candidates:      []string{"wav2vag", "vagconv"},
			Category:        "audio",
			RequiredFor:     "Optional external WAV -> VAG encoder (falls back to 'rcomage vagenc')",
			DownloadHint:    "Optional when RCOmage is installed ('rcomage vagenc' is used automatically).",
			HasBuiltinFallb: true,
			BuiltinNote:     "falls back to 'rcomage vagenc'",
		},
	}
}

// Discover searches local ./tools/ directories (relative to CWD and executable dir) and system PATH.
func Discover(extraDirs ...string) *Registry {
	searchDirs := buildSearchDirs(extraDirs...)
	specs := DefaultSpecs()

	reg := &Registry{
		SearchDirs: searchDirs,
		Statuses:   make(map[ToolID]ToolStatus, len(specs)),
		Ordered:    make([]ToolStatus, 0, len(specs)),
	}

	for _, spec := range specs {
		status := detectTool(spec, searchDirs)
		reg.Statuses[spec.ID] = status
		reg.Ordered = append(reg.Ordered, status)
	}
	return reg
}

// Path returns the resolved executable path for a tool, or empty string if missing.
func (r *Registry) Path(id ToolID) string {
	if st, ok := r.Statuses[id]; ok && st.Found {
		return st.Path
	}
	return ""
}

// Has reports whether the given tool was found.
func (r *Registry) Has(id ToolID) bool {
	return r.Path(id) != ""
}

// ValidateCTFBuild verifies that all external binaries required to compile a .ctf file are present.
// Note: GimConv and ctftool are optional because vita2ctf includes native Go PSP GIM and CXMB CTF implementations.
func (r *Registry) ValidateCTFBuild() error {
	required := []ToolID{ToolRCOmage}
	var missing []string
	for _, id := range required {
		st := r.Statuses[id]
		if !st.Found {
			missing = append(missing, fmt.Sprintf("  - %s: %s", st.Spec.DisplayName, st.Spec.DownloadHint))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required PSP build tools:\n%s\nRun './install-tools.sh' (Linux) or '.\\install-tools.ps1' (Windows), 'vita2ctf check-tools' for diagnostics, or use '--assets-only'", strings.Join(missing, "\n"))
	}
	return nil
}

// ValidateAudio verifies that an AT9 decoder (vgmstream-cli or at9tool) and a VAG encoder (wav2vag or rcomage) are present.
func (r *Registry) ValidateAudio() error {
	var missing []string
	if !r.Has(ToolVgmstream) && !r.Has(ToolAt9Tool) {
		st := r.Statuses[ToolVgmstream]
		missing = append(missing, fmt.Sprintf("  - AT9 decoder (vgmstream-cli or at9tool): %s", st.Spec.DownloadHint))
	}
	if !r.Has(ToolWav2Vag) && !r.Has(ToolRCOmage) {
		st := r.Statuses[ToolWav2Vag]
		missing = append(missing, fmt.Sprintf("  - VAG encoder (rcomage vagenc or wav2vag): %s", st.Spec.DownloadHint))
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing audio conversion tools:\n%s", strings.Join(missing, "\n"))
	}
	return nil
}

func buildSearchDirs(extraDirs ...string) []string {
	seen := make(map[string]struct{})
	var dirs []string
	addWithSubdirs := func(d string) {
		if strings.TrimSpace(d) == "" {
			return
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			return
		}
		key := strings.ToLower(abs)
		if _, exists := seen[key]; exists {
			return
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return
		}
		seen[key] = struct{}{}
		dirs = append(dirs, abs)

		// Also include immediate subdirectories (e.g. ./tools/Rcomage, ./tools/GimConv).
		if entries, err := os.ReadDir(abs); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				sub := filepath.Join(abs, ent.Name())
				subKey := strings.ToLower(sub)
				if _, exists := seen[subKey]; !exists {
					seen[subKey] = struct{}{}
					dirs = append(dirs, sub)
				}
			}
		}
	}

	for _, d := range extraDirs {
		addWithSubdirs(d)
	}
	if cwd, err := os.Getwd(); err == nil {
		addWithSubdirs(filepath.Join(cwd, "tools"))
	}
	if exe, err := os.Executable(); err == nil {
		addWithSubdirs(filepath.Join(filepath.Dir(exe), "tools"))
	}
	return dirs
}

func detectTool(spec ToolSpec, searchDirs []string) ToolStatus {
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".bat", ".cmd", ""}
	}

	// 1. Check local search directories (./tools/ etc.) first so bundled tools take precedence.
	for _, dir := range searchDirs {
		for _, cand := range spec.Candidates {
			for _, ext := range exts {
				p := filepath.Join(dir, cand+ext)
				if info, err := os.Stat(p); err == nil && !info.IsDir() {
					return ToolStatus{
						Spec:   spec,
						Found:  true,
						Path:   p,
						Source: "local (" + dir + ")",
					}
				}
			}
		}
	}

	// 2. Fall back to system PATH.
	for _, cand := range spec.Candidates {
		if p, err := exec.LookPath(cand); err == nil {
			return ToolStatus{
				Spec:   spec,
				Found:  true,
				Path:   p,
				Source: "PATH",
			}
		}
	}

	return ToolStatus{
		Spec:  spec,
		Found: false,
	}
}
