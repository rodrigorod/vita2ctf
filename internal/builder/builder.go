package builder

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vita2ctf/vita2ctf/internal/mapper"
	"github.com/vita2ctf/vita2ctf/internal/media"
	"github.com/vita2ctf/vita2ctf/internal/parser"
	"github.com/vita2ctf/vita2ctf/internal/tools"
)

// Options configures a Vita-to-PSP CTF conversion run.
type Options struct {
	InputDir           string
	BaseFWDir          string
	OutputPath         string
	MappingPath        string
	FirmwareVersion    string // "660" or "661"
	AssetsOnly         bool
	KeepTemp           bool
	GenerateMonthlyBMP bool
	BGMToBoot          bool
	BootClipDuration   time.Duration
	ToolsDir           string
	Logger             *slog.Logger
	OnStep             func(step, detail string, elapsed time.Duration)
}

// ConvertedIcon records a converted PNG icon and its PSP RCO target.
type ConvertedIcon struct {
	RCO             string `json:"rco"`
	ResourceName    string `json:"resource_name"`
	RequestedVitaID string `json:"requested_vita_id"`
	ResolvedVitaID  string `json:"resolved_vita_id"`
	UsedFallback    bool   `json:"used_fallback"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	SourcePath      string `json:"source_path"`
	PNGPath         string `json:"png_path"`
	GIMPath         string `json:"gim_path,omitempty"`
}

// ConvertedSound records a converted VAG sound and its PSP RCO target.
type ConvertedSound struct {
	RCO          string `json:"rco"`
	ResourceName string `json:"resource_name"`
	VitaID       string `json:"vita_id"`
	SourcePath   string `json:"source_path"`
	VAGPath      string `json:"vag_path"`
}

// BuildReport summarizes the outputs and diagnostics of a conversion run.
type BuildReport struct {
	ThemeTitle      string           `json:"theme_title"`
	ThemeProvider   string           `json:"theme_provider"`
	AssetsOnly      bool             `json:"assets_only"`
	OutputPath      string           `json:"output_path"`
	TempDir         string           `json:"temp_dir,omitempty"`
	WallpapersPNG   []string         `json:"wallpapers_png"`
	WallpapersBMP   []string         `json:"wallpapers_bmp"`
	MonthlyBMPPath  string           `json:"monthly_bmp_path,omitempty"`
	Icons           []ConvertedIcon  `json:"icons"`
	Sounds          []ConvertedSound `json:"sounds"`
	MissingIcons    []string         `json:"missing_icons,omitempty"`
	MissingSounds   []string         `json:"missing_sounds,omitempty"`
	SkippedWarnings []string         `json:"skipped_warnings,omitempty"`
	ModifiedRCOs    []string         `json:"modified_rcos,omitempty"`
}

// Pipeline executes the end-to-end PS Vita -> PSP CTF conversion workflow.
type Pipeline struct {
	opts     Options
	log      *slog.Logger
	registry *tools.Registry
}

// New creates a new Pipeline with the provided options.
func New(opts Options) *Pipeline {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if opts.FirmwareVersion == "" {
		opts.FirmwareVersion = "660"
	}
	if opts.BootClipDuration <= 0 {
		opts.BootClipDuration = media.DefaultBootClipDuration
	}
	var extraToolDirs []string
	if opts.ToolsDir != "" {
		extraToolDirs = append(extraToolDirs, opts.ToolsDir)
	}
	return &Pipeline{
		opts:     opts,
		log:      logger,
		registry: tools.Discover(extraToolDirs...),
	}
}

func (p *Pipeline) reportStep(step, detail string, start time.Time) {
	if p.opts.OnStep != nil {
		p.opts.OnStep(step, detail, time.Since(start))
	}
}

// Run executes the conversion pipeline and returns a detailed BuildReport.
func (p *Pipeline) Run(ctx context.Context) (*BuildReport, error) {
	if strings.TrimSpace(p.opts.InputDir) == "" {
		return nil, fmt.Errorf("input PS Vita theme directory is required")
	}

	if !p.opts.AssetsOnly {
		if strings.TrimSpace(p.opts.BaseFWDir) == "" {
			return nil, fmt.Errorf("--base-fw directory (PSP 6.60/6.61 decrypted firmware files) is required unless --assets-only is set")
		}
		if err := p.registry.ValidateCTFBuild(); err != nil {
			return nil, err
		}
	}

	// Create temporary workspace early so .zip inputs can extract into it and clean up via defer.
	tempDir, err := os.MkdirTemp("", "vita2ctf-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary working directory: %w", err)
	}
	if !p.opts.KeepTemp {
		defer func() {
			if rmErr := os.RemoveAll(tempDir); rmErr != nil {
				p.log.Warn("failed to clean up temp directory", "path", tempDir, "error", rmErr)
			}
		}()
	} else {
		p.log.Info("preserving temporary directory (--keep-temp)", "path", tempDir)
	}

	// Support .zip theme archives transparently alongside extracted folders.
	inputDir := p.opts.InputDir
	if strings.EqualFold(filepath.Ext(inputDir), ".zip") && fileExists(inputDir) {
		tZip := time.Now()
		extractedDir, err := extractThemeZip(inputDir, filepath.Join(tempDir, "zip_input"))
		if err != nil {
			return nil, err
		}
		p.reportStep("Extracted zip archive", filepath.Base(inputDir), tZip)
		inputDir = extractedDir
	}

	// 1. Parse PS Vita theme.xml.
	t0 := time.Now()
	p.log.Info("parsing PS Vita theme", "input", inputDir)
	theme, err := parser.ParseThemeDir(inputDir)
	if err != nil {
		return nil, err
	}
	p.log.Info("theme metadata loaded",
		"title", theme.Info.Title,
		"provider", theme.Info.Provider,
		"backgrounds", len(theme.Backgrounds),
		"icons", len(theme.Icons),
		"has_bgm", theme.BGMPath != "",
		"sfx_count", len(theme.SFX),
	)
	themeLabel := theme.Info.Title
	if themeLabel == "" {
		themeLabel = filepath.Base(theme.RootDir)
	}
	p.reportStep("Parsed theme.xml", fmt.Sprintf("%s (%d icons, %d wallpapers)", themeLabel, len(theme.Icons), len(theme.Backgrounds)), t0)

	// 2. Load icon/sound mapping (embedded default or external override).
	m, err := mapper.Load(p.opts.MappingPath)
	if err != nil {
		return nil, err
	}
	if p.opts.MappingPath != "" {
		p.log.Info("loaded custom mapping", "path", p.opts.MappingPath, "version", m.Config().Version)
	} else {
		p.log.Debug("loaded embedded default mapping", "version", m.Config().Version)
	}

	report := &BuildReport{
		ThemeTitle:    theme.Info.Title,
		ThemeProvider: theme.Info.Provider,
		AssetsOnly:    p.opts.AssetsOnly,
	}
	if p.opts.KeepTemp {
		report.TempDir = tempDir
	}

	// Determine where converted assets are written.
	var assetsRoot string
	if p.opts.AssetsOnly {
		assetsRoot = p.opts.OutputPath
		if strings.TrimSpace(assetsRoot) == "" {
			slug := sanitizeSlug(theme.Info.Title)
			if slug == "" {
				slug = filepath.Base(theme.RootDir)
			}
			assetsRoot = slug + "_psp_assets"
		}
		absOut, err := filepath.Abs(assetsRoot)
		if err != nil {
			return nil, fmt.Errorf("resolve output directory %q: %w", assetsRoot, err)
		}
		assetsRoot = absOut
		report.OutputPath = assetsRoot
	} else {
		assetsRoot = filepath.Join(tempDir, "assets")
		outCTF := p.opts.OutputPath
		if strings.TrimSpace(outCTF) == "" {
			slug := sanitizeSlug(theme.Info.Title)
			if slug == "" {
				slug = filepath.Base(theme.RootDir)
			}
			outCTF = slug + ".ctf"
		}
		absOut, err := filepath.Abs(outCTF)
		if err != nil {
			return nil, fmt.Errorf("resolve output CTF path %q: %w", outCTF, err)
		}
		report.OutputPath = absOut
	}

	// 4. Filter available theme files that actually exist on disk.
	existingIcons := make(map[string]string, len(theme.Icons))
	for k, path := range theme.Icons {
		if fileExists(path) {
			existingIcons[k] = path
		} else {
			msg := fmt.Sprintf("icon %q references missing file %s", k, path)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
		}
	}

	existingSounds := make(map[string]string, len(theme.SFX))
	for k, path := range theme.SFX {
		if fileExists(path) {
			existingSounds[k] = path
		} else {
			msg := fmt.Sprintf("sound %q references missing file %s", k, path)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
		}
	}

	// 5. Resolve mappings.
	resolved := m.Resolve(existingIcons, existingSounds)
	report.MissingIcons = resolved.MissingIcons
	report.MissingSounds = resolved.MissingSounds

	// 6. Convert icons (CatmullRom -> 42x42 / 32x32 32-bit PNG with Vita bubble mask;
	// shadow/focus slots get clean transparent PNGs so no grey square boxes appear on PSP XMB).
	tIcons := time.Now()
	p.log.Info("converting icons", "targets", len(resolved.Icons))
	for _, ri := range resolved.Icons {
		rcoStem := strings.TrimSuffix(ri.Target.RCO, filepath.Ext(ri.Target.RCO))
		dstPNG := filepath.Join(assetsRoot, "icons", rcoStem, ri.Target.ResourceName+".png")
		if ri.Target.Category == "shadow" || ri.Target.Category == "focus" {
			if err := media.WriteTransparentPNG(dstPNG, ri.Target.Width, ri.Target.Height); err != nil {
				return nil, fmt.Errorf("create transparent %s texture %s: %w", ri.Target.Category, ri.Target.ResourceName, err)
			}
		} else {
			if err := media.ConvertIcon(ri.SourcePath, dstPNG, ri.Target.Width, ri.Target.Height); err != nil {
				return nil, fmt.Errorf("convert icon %s (%s -> %s): %w", ri.Target.ResourceName, ri.SourcePath, dstPNG, err)
			}
		}
		if ri.UsedFallback {
			p.log.Debug("icon mapped via fallback",
				"target", ri.Target.RCO+"/"+ri.Target.ResourceName,
				"requested", ri.RequestedVitaID,
				"fallback", ri.ResolvedVitaID,
			)
		}
		report.Icons = append(report.Icons, ConvertedIcon{
			RCO:             ri.Target.RCO,
			ResourceName:    ri.Target.ResourceName,
			RequestedVitaID: ri.RequestedVitaID,
			ResolvedVitaID:  ri.ResolvedVitaID,
			UsedFallback:    ri.UsedFallback,
			Width:           ri.Target.Width,
			Height:          ri.Target.Height,
			SourcePath:      ri.SourcePath,
			PNGPath:         dstPNG,
		})
	}
	p.reportStep("Converted icons", fmt.Sprintf("%d PSP textures (42x42 / 32x32)", len(report.Icons)), tIcons)

	// 7. Convert wallpapers (960x544 -> 480x272 PNG/BMP) and optionally generate 01-12.bmp.
	tWalls := time.Now()
	var validBGPaths []string
	for _, bg := range theme.Backgrounds {
		if fileExists(bg.ImagePath) {
			validBGPaths = append(validBGPaths, bg.ImagePath)
		} else {
			msg := fmt.Sprintf("background #%d references missing file %s", bg.Index+1, bg.ImagePath)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
		}
	}
	if len(validBGPaths) == 0 && fileExists(theme.StartScreen.ImagePath) {
		p.log.Info("no HomeProperty backgrounds found, falling back to StartScreen image")
		validBGPaths = append(validBGPaths, theme.StartScreen.ImagePath)
	}

	p.log.Info("converting wallpapers", "count", len(validBGPaths))
	for idx, bgPath := range validBGPaths {
		name := fmt.Sprintf("bg_%02d", idx+1)
		dstPNG := filepath.Join(assetsRoot, "wallpapers", name+".png")
		dstBMP := filepath.Join(assetsRoot, "wallpapers", name+".bmp")
		if err := media.ConvertWallpaper(bgPath, dstPNG, dstBMP); err != nil {
			return nil, fmt.Errorf("convert wallpaper %s: %w", bgPath, err)
		}
		report.WallpapersPNG = append(report.WallpapersPNG, dstPNG)
		report.WallpapersBMP = append(report.WallpapersBMP, dstBMP)
	}

	if p.opts.GenerateMonthlyBMP && len(validBGPaths) > 0 {
		monthlyPath := filepath.Join(assetsRoot, "wallpapers", "01-12.bmp")
		p.log.Info("generating monthly wallpaper 01-12.bmp", "pages", len(validBGPaths), "dst", monthlyPath)
		if err := media.GenerateMonthlyBMP(validBGPaths, monthlyPath); err != nil {
			return nil, fmt.Errorf("generate 01-12.bmp: %w", err)
		}
		report.MonthlyBMPPath = monthlyPath
	}
	wallDetail := fmt.Sprintf("%d wallpapers (480x272)", len(report.WallpapersPNG))
	if report.MonthlyBMPPath != "" {
		wallDetail += " + 01-12.bmp"
	}
	p.reportStep("Converted wallpapers", wallDetail, tWalls)

	// 8. Convert audio (SFX + optional BGM-to-coldboot).
	p.convertAudio(ctx, theme, resolved.Sounds, assetsRoot, tempDir, report)

	// 9. Write conversion manifest inside assetsRoot.
	manifestPath := filepath.Join(assetsRoot, "manifest.json")
	if err := writeJSONFile(manifestPath, report); err != nil {
		return nil, fmt.Errorf("write manifest.json: %w", err)
	}

	if p.opts.AssetsOnly {
		p.log.Info("assets-only conversion complete", "output", assetsRoot, "icons", len(report.Icons), "wallpapers", len(report.WallpapersPNG))
		return report, nil
	}

	// 10. Full PSP RCO decompile -> inject -> recompile -> ctftool pack.
	if err := p.buildCTF(ctx, tempDir, report); err != nil {
		return nil, err
	}

	p.log.Info("CTF theme generated successfully", "output", report.OutputPath, "modified_rcos", len(report.ModifiedRCOs))
	return report, nil
}

func (p *Pipeline) convertAudio(ctx context.Context, theme *parser.Theme, resolvedSounds []mapper.ResolvedSound, assetsRoot, tempDir string, report *BuildReport) {
	audioConv := &media.AudioConverter{
		VgmstreamPath: p.registry.Path(tools.ToolVgmstream),
		At9ToolPath:   p.registry.Path(tools.ToolAt9Tool),
		Wav2VagPath:   p.registry.Path(tools.ToolWav2Vag),
		RCOmagePath:   p.registry.Path(tools.ToolRCOmage),
		Logger:        p.log,
	}
	audioTmp := filepath.Join(tempDir, "audio_tmp")

	// Handle Vita BGM explicitly (PSP XMB has no native looping BGM).
	if theme.BGMPath != "" {
		if !fileExists(theme.BGMPath) {
			msg := fmt.Sprintf("BGM references missing file %s", theme.BGMPath)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
		} else if !p.opts.BGMToBoot {
			p.log.Info("ignoring PS Vita BGM (PSP XMB does not natively support looping BGM; pass --bgm-to-boot to convert a short clip into a coldboot sound)", "bgm", theme.BGMPath)
		} else if !audioConv.CanDecodeAT9() || !audioConv.CanEncodeVAG() {
			msg := "cannot convert BGM to coldboot .vag: missing vgmstream-cli/at9tool or wav2vag"
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
		} else {
			dstVAG := filepath.Join(assetsRoot, "sounds", "opening_plugin", "snd_boot.vag")
			p.log.Info("converting Vita BGM excerpt to PSP coldboot sound", "duration", p.opts.BootClipDuration, "dst", dstVAG)
			if err := audioConv.ConvertBGMToBoot(ctx, theme.BGMPath, dstVAG, audioTmp, p.opts.BootClipDuration); err != nil {
				msg := fmt.Sprintf("failed to convert BGM to coldboot sound: %v", err)
				p.log.Warn(msg)
				report.SkippedWarnings = append(report.SkippedWarnings, msg)
			} else {
				report.Sounds = append(report.Sounds, ConvertedSound{
					RCO:          "opening_plugin.rco",
					ResourceName: "snd_boot",
					VitaID:       "bgm_boot",
					SourcePath:   theme.BGMPath,
					VAGPath:      dstVAG,
				})
			}
		}
	}

	// Handle SFX sounds.
	if len(resolvedSounds) == 0 {
		return
	}
	if !audioConv.CanEncodeVAG() {
		msg := fmt.Sprintf("skipping %d sound effect(s): wav2vag not found (run 'vita2ctf check-tools')", len(resolvedSounds))
		p.log.Warn(msg)
		report.SkippedWarnings = append(report.SkippedWarnings, msg)
		return
	}

	for _, rs := range resolvedSounds {
		needsAT9 := !strings.EqualFold(filepath.Ext(rs.SourcePath), ".wav")
		if needsAT9 && !audioConv.CanDecodeAT9() {
			msg := fmt.Sprintf("skipping SFX %q (%s): no AT9 decoder found (vgmstream-cli or at9tool)", rs.Rule.VitaID, rs.SourcePath)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
			continue
		}
		rcoStem := strings.TrimSuffix(rs.Rule.RCO, filepath.Ext(rs.Rule.RCO))
		dstVAG := filepath.Join(assetsRoot, "sounds", rcoStem, rs.Rule.ResourceName+".vag")
		if err := audioConv.ConvertSFX(ctx, rs.SourcePath, dstVAG, audioTmp); err != nil {
			msg := fmt.Sprintf("failed to convert SFX %q: %v", rs.Rule.VitaID, err)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
			continue
		}
		report.Sounds = append(report.Sounds, ConvertedSound{
			RCO:          rs.Rule.RCO,
			ResourceName: rs.Rule.ResourceName,
			VitaID:       rs.Rule.VitaID,
			SourcePath:   rs.SourcePath,
			VAGPath:      dstVAG,
		})
	}
}

func (p *Pipeline) buildCTF(ctx context.Context, tempDir string, report *BuildReport) error {
	stageDir := filepath.Join(tempDir, "ctf_stage")
	packDir := filepath.Join(tempDir, "ctf_pack")
	packResDir := filepath.Join(packDir, "vsh", "resource")
	if err := os.MkdirAll(packResDir, 0o755); err != nil {
		return fmt.Errorf("create CTF pack directory: %w", err)
	}

	// Copy user-supplied decrypted firmware base files into staging directory without mutating --base-fw.
	if err := copyBaseFWToStage(p.opts.BaseFWDir, stageDir); err != nil {
		return fmt.Errorf("stage base firmware files from %q: %w", p.opts.BaseFWDir, err)
	}

	// Place generated 01-12.bmp (and 01-12_03g.bmp for PSP-3000/Go/Street) into the pack directory.
	// Only modified files are packed into the .ctf so it stays lean and within CXMB's 5 KiB header heap limit.
	if report.MonthlyBMPPath != "" {
		if err := copyFile(report.MonthlyBMPPath, filepath.Join(packResDir, "01-12.bmp")); err != nil {
			return fmt.Errorf("copy 01-12.bmp to pack dir: %w", err)
		}
		if err := copyFile(report.MonthlyBMPPath, filepath.Join(packResDir, "01-12_03g.bmp")); err != nil {
			return fmt.Errorf("copy 01-12_03g.bmp to pack dir: %w", err)
		}
	}

	// Group converted icons and sounds by target RCO filename.
	iconsByRCO := make(map[string][]*ConvertedIcon)
	for i := range report.Icons {
		ic := &report.Icons[i]
		iconsByRCO[ic.RCO] = append(iconsByRCO[ic.RCO], ic)
	}
	soundsByRCO := make(map[string][]ConvertedSound)
	for _, snd := range report.Sounds {
		soundsByRCO[snd.RCO] = append(soundsByRCO[snd.RCO], snd)
	}

	rcoSet := make(map[string]struct{})
	for rco := range iconsByRCO {
		rcoSet[rco] = struct{}{}
	}
	for rco := range soundsByRCO {
		rcoSet[rco] = struct{}{}
	}

	rcoNames := make([]string, 0, len(rcoSet))
	for rco := range rcoSet {
		rcoNames = append(rcoNames, rco)
	}
	sort.Strings(rcoNames)

	gimConvPath := p.registry.Path(tools.ToolGimConv)
	gimConvDir := filepath.Dir(gimConvPath)
	rcoMagePath := p.registry.Path(tools.ToolRCOmage)
	rcoMageDir := filepath.Dir(rcoMagePath)
	ctfToolPath := p.registry.Path(tools.ToolCTFTool)

	for _, rcoName := range rcoNames {
		baseRCO, err := locateRCO(stageDir, rcoName)
		if err != nil {
			msg := fmt.Sprintf("skipping %s: not found in --base-fw (%s)", rcoName, p.opts.BaseFWDir)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
			continue
		}

		rcoWorkDir := filepath.Join(tempDir, "rco_work", strings.TrimSuffix(rcoName, filepath.Ext(rcoName)))
		gimDir := filepath.Join(rcoWorkDir, "gim")
		dumpImgDir := filepath.Join(rcoWorkDir, "dump_images")
		dumpSndDir := filepath.Join(rcoWorkDir, "dump_sounds")
		for _, d := range []string{gimDir, dumpImgDir, dumpSndDir} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return fmt.Errorf("create RCO work directory: %w", err)
			}
		}

		// Step A: Convert PNG icons to PSP .gim textures (native pure-Go encoder works on Linux/Windows/macOS;
		// external GimConv is used if installed on Windows).
		imgReplacements := make(map[string]string)
		for _, ic := range iconsByRCO[rcoName] {
			dstGIM := filepath.Join(gimDir, ic.ResourceName+".gim")
			if gimConvPath != "" {
				if err := p.runExecInDir(ctx, gimConvDir, gimConvPath,
					ic.PNGPath,
					"-o", dstGIM,
					"-bpp32",
				); err != nil {
					p.log.Warn("external GimConv failed, falling back to native Go PSP GIM encoder", "icon", ic.ResourceName, "error", err)
					if natErr := media.ConvertPNGToGIM(ic.PNGPath, dstGIM); natErr != nil {
						return fmt.Errorf("GIM conversion failed for %s: %w", ic.ResourceName, natErr)
					}
				}
			} else {
				if err := media.ConvertPNGToGIM(ic.PNGPath, dstGIM); err != nil {
					return fmt.Errorf("native GIM conversion failed for %s: %w", ic.ResourceName, err)
				}
			}
			ic.GIMPath = dstGIM
			imgReplacements[ic.ResourceName] = dstGIM
		}

		sndReplacements := make(map[string]string)
		for _, snd := range soundsByRCO[rcoName] {
			sndReplacements[snd.ResourceName] = snd.VAGPath
		}

		// Step B: Transcode RLZ -> ZLIB natively if needed, then decompile base .rco with RCOmage.
		rcoForDump := baseRCO
		transcodedRCO := filepath.Join(rcoWorkDir, "base_zlib.rco")
		wasRLZ, err := ConvertRLZRCOToZlib(baseRCO, transcodedRCO)
		if err != nil {
			return fmt.Errorf("decompress RLZ RCO %s: %w", rcoName, err)
		}
		if wasRLZ {
			p.log.Info("decompressed RLZ RCO to ZLIB natively in Go", "rco", rcoName)
			rcoForDump = transcodedRCO
		}

		dumpXML := filepath.Join(rcoWorkDir, "dump.xml")
		p.log.Info("decompiling RCO", "rco", rcoName)
		if err := p.runExecInDir(ctx, rcoMageDir, rcoMagePath,
			"dump", rcoForDump, dumpXML,
			"--images", dumpImgDir,
			"--sounds", dumpSndDir,
			"--ini-dir", rcoMageDir,
		); err != nil {
			return fmt.Errorf("RCOmage dump failed for %s: %w", rcoName, err)
		}

		// Step C: Patch RCOmage XML resource paths automatically.
		imgCount, sndCount, err := PatchRCOXML(dumpXML, imgReplacements, sndReplacements)
		if err != nil {
			return fmt.Errorf("patch XML for %s: %w", rcoName, err)
		}
		p.log.Info("patched RCO XML", "rco", rcoName, "images_replaced", imgCount, "sounds_replaced", sndCount)

		if imgCount == 0 && sndCount == 0 {
			msg := fmt.Sprintf("no matching resource names found in %s XML; keeping original RCO", rcoName)
			p.log.Warn(msg)
			report.SkippedWarnings = append(report.SkippedWarnings, msg)
			continue
		}

		// Step D: Recompile patched XML into .rco with RCOmage (--no-convgim keeps Linux 100% Wine-free).
		rebuiltRCO := filepath.Join(rcoWorkDir, rcoName)
		p.log.Info("recompiling RCO", "rco", rcoName)
		if err := p.runExecInDir(ctx, rcoMageDir, rcoMagePath,
			"compile", dumpXML, rebuiltRCO,
			"--pack-hdr", "zlib",
			"--no-convgim",
			"--ini-dir", rcoMageDir,
		); err != nil {
			return fmt.Errorf("RCOmage compile failed for %s: %w", rcoName, err)
		}

		if err := copyFile(rebuiltRCO, filepath.Join(packResDir, rcoName)); err != nil {
			return fmt.Errorf("stage rebuilt RCO %s: %w", rcoName, err)
		}
		report.ModifiedRCOs = append(report.ModifiedRCOs, rcoName)
	}
	if len(report.ModifiedRCOs) > 0 {
		p.reportStep("Patched & rebuilt RCOs", strings.Join(report.ModifiedRCOs, ", "), time.Now())
	}

	// Step E: Pack final .ctf (uses native Go CXMB 6.60/6.61 packer by default, or external ctftool if installed).
	tPack := time.Now()
	if err := os.MkdirAll(filepath.Dir(report.OutputPath), 0o755); err != nil {
		return fmt.Errorf("create output directory for CTF: %w", err)
	}
	if ctfToolPath != "" {
		p.log.Info("packing final CTF theme with external ctftool", "output", report.OutputPath, "fw", p.opts.FirmwareVersion)
		if err := p.runExecInDir(ctx, filepath.Dir(ctfToolPath), ctfToolPath,
			"-c", packDir, report.OutputPath,
			"-v", p.opts.FirmwareVersion,
		); err != nil {
			return fmt.Errorf("ctftool failed: %w", err)
		}
		return nil
	}

	previewImg := ""
	if len(report.WallpapersPNG) > 0 {
		previewImg = report.WallpapersPNG[0]
	}
	wallpaperBMP := ""
	if len(report.WallpapersBMP) > 0 {
		wallpaperBMP = report.WallpapersBMP[0]
	}
	p.log.Info("packing final CTF theme with built-in native CXMB packer", "output", report.OutputPath, "fw", p.opts.FirmwareVersion)
	ctfInfo, err := PackNativeCTF(CTFPackOptions{
		StageDir:        packDir,
		OutputPath:      report.OutputPath,
		FirmwareVersion: p.opts.FirmwareVersion,
		ThemeTitle:      report.ThemeTitle,
		PreviewImage:    previewImg,
		WallpaperBMP:    wallpaperBMP,
	})
	if err != nil {
		return fmt.Errorf("native CTF packer failed: %w", err)
	}
	p.log.Info("native CXMB CTF packed", "entries", ctfInfo.FileCount, "magic", fmt.Sprintf("0x%08X", ctfInfo.Magic))
	p.reportStep("Packed CXMB CTF", fmt.Sprintf("%d entries (FW %s)", ctfInfo.FileCount, p.opts.FirmwareVersion), tPack)
	return nil
}

func (p *Pipeline) runExecInDir(ctx context.Context, workDir, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	p.log.Debug("executing external tool", "bin", bin, "dir", workDir, "args", args)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v failed: %w\n%s", filepath.Base(bin), args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// copyBaseFWToStage copies files from --base-fw into the CTF staging directory.
// It supports both a flash0 hierarchy (vsh/resource/*.rco, vsh/module/*.prx) and flat folders.
func copyBaseFWToStage(baseFWDir, stageDir string) error {
	info, err := os.Stat(baseFWDir)
	if err != nil {
		return fmt.Errorf("access --base-fw %q: %w", baseFWDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("--base-fw %q is not a directory", baseFWDir)
	}

	hasVSH := dirExists(filepath.Join(baseFWDir, "vsh"))
	isVSHDir := !hasVSH && (dirExists(filepath.Join(baseFWDir, "resource")) || dirExists(filepath.Join(baseFWDir, "module")))
	return filepath.WalkDir(baseFWDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(baseFWDir, path)
		if err != nil {
			return err
		}

		var dst string
		switch {
		case hasVSH:
			dst = filepath.Join(stageDir, rel)
		case isVSHDir:
			dst = filepath.Join(stageDir, "vsh", rel)
		default:
			ext := strings.ToLower(filepath.Ext(d.Name()))
			switch ext {
			case ".rco", ".bmp", ".pmf", ".rco.bak":
				dst = filepath.Join(stageDir, "vsh", "resource", d.Name())
			case ".prx":
				dst = filepath.Join(stageDir, "vsh", "module", d.Name())
			default:
				dst = filepath.Join(stageDir, rel)
			}
		}

		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return copyFile(path, dst)
	})
}

func locateRCO(stageDir, rcoName string) (string, error) {
	candidates := []string{
		filepath.Join(stageDir, "vsh", "resource", rcoName),
		filepath.Join(stageDir, rcoName),
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c, nil
		}
	}
	return "", os.ErrNotExist
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

func writeJSONFile(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('_')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "_")
}

// extractThemeZip unpacks a PS Vita .zip theme into dstDir with zip-slip protection
// and returns the directory containing theme.xml (root or nested subfolder).
func extractThemeZip(zipPath, dstDir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("open zip %q: %w", zipPath, err)
	}
	defer zr.Close()

	cleanRoot := filepath.Clean(dstDir) + string(os.PathSeparator)
	var themeXMLDir string

	for _, f := range zr.File {
		target := filepath.Join(dstDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanRoot) && filepath.Clean(target) != filepath.Clean(dstDir) {
			return "", fmt.Errorf("zip entry %q escapes extraction directory", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(target)
		if err != nil {
			_ = rc.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, rc)
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if strings.EqualFold(filepath.Base(target), "theme.xml") && themeXMLDir == "" {
			themeXMLDir = filepath.Dir(target)
		}
	}

	if themeXMLDir == "" {
		return "", fmt.Errorf("zip archive %q does not contain theme.xml", zipPath)
	}
	return themeXMLDir, nil
}
