package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/vita2ctf/vita2ctf/internal/builder"
	"github.com/vita2ctf/vita2ctf/internal/media"
	"github.com/vita2ctf/vita2ctf/internal/tools"
	"github.com/vita2ctf/vita2ctf/internal/ui"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	printer := ui.New(os.Stdout)
	if err := newRootCmd(printer).Execute(); err != nil {
		printer.StepError(err)
		os.Exit(1)
	}
}

func newRootCmd(printer *ui.Printer) *cobra.Command {
	if printer == nil {
		printer = ui.New(os.Stdout)
	}
	var verbose bool

	rootCmd := &cobra.Command{
		Use:           "vita2ctf",
		Short:         "Convert PS Vita LiveArea themes into PSP CXMB 6.60/6.61 CTF themes",
		Long:          "vita2ctf parses a PS Vita theme folder (theme.xml), converts wallpapers, icons and audio for the PSP XMB, maps icons via an embedded or custom JSON table, and compiles a CXMB 6.60/6.61 .ctf theme.",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Enable detailed debug logging")

	rootCmd.AddCommand(newConvertCmd(printer, &verbose))
	rootCmd.AddCommand(newCheckToolsCmd(printer, &verbose))

	return rootCmd
}

func newLogger(verbose bool) *slog.Logger {
	if !verbose {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
}

func newConvertCmd(printer *ui.Printer, verbose *bool) *cobra.Command {
	var (
		inputDir           string
		baseFWDir          string
		outputPath         string
		mappingPath        string
		fwVersion          string
		toolsDir           string
		assetsOnly         bool
		keepTemp           bool
		generateMonthlyBMP bool
		bgmToBoot          bool
		bootDuration       time.Duration
	)

	cmd := &cobra.Command{
		Use:   "convert",
		Short: "Convert a PS Vita theme folder into PSP assets or a .ctf theme",
		Example: `  # Quick preview without external PSP tools
  vita2ctf convert -i ./my_vita_theme -o ./out_assets --assets-only

  # Full conversion to a PSP 6.61 CXMB .ctf theme
  vita2ctf convert -i ./my_vita_theme -b ./psp_fw_661 -o ./my_theme.ctf --fw-version 661`,
		RunE: func(cmd *cobra.Command, args []string) error {
			modeLabel := fmt.Sprintf("PS Vita → PSP CXMB %s", fwVersion)
			if assetsOnly {
				modeLabel = "PS Vita → PSP Assets (--assets-only)"
			}
			printer.Banner(version, modeLabel)

			startedAt := time.Now()
			logger := newLogger(*verbose)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			baseOpts := builder.Options{
				BaseFWDir:          baseFWDir,
				MappingPath:        mappingPath,
				FirmwareVersion:    fwVersion,
				AssetsOnly:         assetsOnly,
				KeepTemp:           keepTemp,
				GenerateMonthlyBMP: generateMonthlyBMP,
				BGMToBoot:          bgmToBoot,
				BootClipDuration:   bootDuration,
				ToolsDir:           toolsDir,
				Logger:             logger,
			}

			// Automatic batch mode when -i is a folder containing multiple theme dirs / .zip files.
			if batchInputs := discoverBatchInputs(inputDir); len(batchInputs) > 0 {
				return runBatchConvert(ctx, printer, batchInputs, outputPath, baseOpts, startedAt)
			}

			baseOpts.InputDir = inputDir
			baseOpts.OutputPath = outputPath
			baseOpts.OnStep = func(step, detail string, elapsed time.Duration) {
				printer.StepDone(step, detail, elapsed)
			}

			report, err := builder.New(baseOpts).Run(ctx)
			if err != nil {
				return err
			}

			for _, w := range report.SkippedWarnings {
				printer.StepWarn(w)
			}
			printSummaryCard(printer, report, time.Since(startedAt))
			return nil
		},
	}

	cmd.Flags().StringVarP(&inputDir, "input", "i", "", "PS Vita theme folder, .zip archive, or folder of themes for batch mode (required)")
	cmd.Flags().StringVarP(&baseFWDir, "base-fw", "b", "", "Folder with decrypted PSP 6.60/6.61 firmware .rco/.prx files")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Output .ctf file path (or output directory when --assets-only is set)")
	cmd.Flags().BoolVar(&assetsOnly, "assets-only", false, "Stop after media conversion and mapping without invoking PSP RCO/CTF tools")
	cmd.Flags().StringVar(&mappingPath, "mapping", "", "Path to a custom JSON icon/sound mapping file")
	cmd.Flags().BoolVar(&keepTemp, "keep-temp", false, "Keep temporary working directory for debugging")
	cmd.Flags().BoolVar(&generateMonthlyBMP, "monthly-bmp", true, "Generate PSP 01-12.bmp from Vita background pages")
	cmd.Flags().BoolVar(&bgmToBoot, "bgm-to-boot", false, "Convert a short excerpt of Vita BGM into a PSP coldboot sound (snd_boot.vag)")
	cmd.Flags().DurationVar(&bootDuration, "boot-duration", media.DefaultBootClipDuration, "Clip duration when --bgm-to-boot is enabled")
	cmd.Flags().StringVar(&fwVersion, "fw-version", "660", "Target PSP CXMB firmware version (660 or 661)")
	cmd.Flags().StringVar(&toolsDir, "tools-dir", "", "Additional directory to search for external CLI tools")

	_ = cmd.MarkFlagRequired("input")

	return cmd
}

func newCheckToolsCmd(printer *ui.Printer, verbose *bool) *cobra.Command {
	var toolsDir string

	cmd := &cobra.Command{
		Use:   "check-tools",
		Short: "Check availability of external PSP and audio CLI tools",
		RunE: func(cmd *cobra.Command, args []string) error {
			printer.Banner(version, "External Tool Diagnostics")

			logger := newLogger(*verbose)
			var extra []string
			if toolsDir != "" {
				extra = append(extra, toolsDir)
			}
			reg := tools.Discover(extra...)
			logger.Debug("searched tool directories", "dirs", reg.SearchDirs)

			printer.Section("PSP Theme Compilation")
			for _, st := range reg.Ordered {
				if st.Spec.Category != "psp" {
					continue
				}
				renderToolRow(printer, st, false)
			}

			fmt.Fprintln(printer.Out)
			printer.Section("Audio Conversion (.at9 → .vag)")
			hasAT9 := reg.Has(tools.ToolVgmstream) || reg.Has(tools.ToolAt9Tool)
			for _, st := range reg.Ordered {
				if st.Spec.Category != "audio" {
					continue
				}
				isOptional := st.Spec.ID == tools.ToolAt9Tool && hasAT9
				renderToolRow(printer, st, isOptional)
			}

			ctfErr := reg.ValidateCTFBuild()
			audioErr := reg.ValidateAudio()

			ctfStatus := printer.Green("Ready for full .ctf compilation")
			if ctfErr != nil {
				ctfStatus = printer.Yellow("Missing RCOmage (--assets-only still works)")
			}
			audioStatus := printer.Green("Ready (.at9 → .wav → .vag)")
			if audioErr != nil {
				audioStatus = printer.Yellow("Incomplete (audio conversion will be skipped)")
			}

			printer.Card("Status", []ui.KV{
				{Key: "CTF Build", Value: ctfStatus},
				{Key: "Audio", Value: audioStatus},
			})

			if ctfErr != nil {
				return fmt.Errorf("one or more required PSP build tools are missing")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&toolsDir, "tools-dir", "", "Additional directory to search for external CLI tools")
	return cmd
}

func renderToolRow(printer *ui.Printer, st tools.ToolStatus, optional bool) {
	if st.Found {
		printer.ToolRow("ok", st.Spec.DisplayName, st.Path, "")
		return
	}
	if st.Spec.HasBuiltinFallb {
		printer.ToolRow("builtin", st.Spec.DisplayName, st.Spec.BuiltinNote, "")
		return
	}
	if optional {
		printer.ToolRow("optional", st.Spec.DisplayName, "optional (vgmstream-cli already installed)", "")
		return
	}
	printer.ToolRow("missing", st.Spec.DisplayName, st.Spec.RequiredFor, st.Spec.DownloadHint)
}

func printSummaryCard(printer *ui.Printer, r *builder.BuildReport, total time.Duration) {
	title := "CTF Build Complete"
	if r.AssetsOnly {
		title = "Assets Conversion Complete"
	}

	rows := []ui.KV{}
	if r.ThemeTitle != "" {
		themeStr := printer.Bold(r.ThemeTitle)
		if r.ThemeProvider != "" {
			themeStr += " " + printer.Dim("by "+r.ThemeProvider)
		}
		rows = append(rows, ui.KV{Key: "Theme", Value: themeStr})
	}

	outDisplay := printer.Green(r.OutputPath)
	if !r.AssetsOnly {
		if info, err := os.Stat(r.OutputPath); err == nil {
			outDisplay += " " + printer.Dim("("+ui.HumanBytes(info.Size())+")")
		}
	}
	rows = append(rows, ui.KV{Key: "Output", Value: outDisplay})
	rows = append(rows, ui.KV{Key: "Icons", Value: fmt.Sprintf("%d textures", len(r.Icons))})
	rows = append(rows, ui.KV{Key: "Wallpapers", Value: fmt.Sprintf("%d (480×272)", len(r.WallpapersPNG))})
	if len(r.Sounds) > 0 {
		rows = append(rows, ui.KV{Key: "Sounds", Value: fmt.Sprintf("%d (.vag)", len(r.Sounds))})
	}
	if len(r.ModifiedRCOs) > 0 {
		rows = append(rows, ui.KV{Key: "Modified RCOs", Value: strings.Join(r.ModifiedRCOs, ", ")})
	}
	if r.TempDir != "" {
		rows = append(rows, ui.KV{Key: "Temp Dir", Value: printer.Dim(r.TempDir)})
	}
	rows = append(rows, ui.KV{Key: "Elapsed", Value: printer.Dim(fmt.Sprintf("%.2fs", total.Seconds()))})

	printer.Card(title, rows)
}

// discoverBatchInputs returns child theme folders (containing theme.xml) and .zip files
// when inputPath is a directory that does not itself contain theme.xml.
func discoverBatchInputs(inputPath string) []string {
	info, err := os.Stat(inputPath)
	if err != nil || !info.IsDir() {
		return nil
	}
	if _, err := os.Stat(filepath.Join(inputPath, "theme.xml")); err == nil {
		return nil
	}
	entries, err := os.ReadDir(inputPath)
	if err != nil {
		return nil
	}
	var inputs []string
	for _, e := range entries {
		full := filepath.Join(inputPath, e.Name())
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(full, "theme.xml")); err == nil {
				inputs = append(inputs, full)
			}
		} else if strings.EqualFold(filepath.Ext(e.Name()), ".zip") {
			inputs = append(inputs, full)
		}
	}
	sort.Strings(inputs)
	return inputs
}

func runBatchConvert(ctx context.Context, printer *ui.Printer, inputs []string, outDir string, baseOpts builder.Options, startedAt time.Time) error {
	if strings.TrimSpace(outDir) == "" {
		outDir = "out_batch"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create batch output directory %q: %w", outDir, err)
	}

	printer.Section(fmt.Sprintf("Batch mode · %d themes → %s", len(inputs), outDir))

	succeeded, failed := 0, 0
	for i, in := range inputs {
		stem := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
		opts := baseOpts
		opts.InputDir = in
		if opts.AssetsOnly {
			opts.OutputPath = filepath.Join(outDir, stem+"_assets")
		} else {
			opts.OutputPath = filepath.Join(outDir, stem+".ctf")
		}

		t := time.Now()
		report, err := builder.New(opts).Run(ctx)
		if err != nil {
			failed++
			printer.StepWarn(fmt.Sprintf("[%d/%d] %s failed: %v", i+1, len(inputs), filepath.Base(in), err))
			continue
		}
		succeeded++
		printer.StepDone(fmt.Sprintf("[%d/%d] %s", i+1, len(inputs), filepath.Base(in)), filepath.Base(report.OutputPath), time.Since(t))
	}

	printer.Card("Batch Complete", []ui.KV{
		{Key: "Output Dir", Value: printer.Green(outDir)},
		{Key: "Succeeded", Value: fmt.Sprintf("%d / %d", succeeded, len(inputs))},
		{Key: "Failed", Value: fmt.Sprintf("%d", failed)},
		{Key: "Elapsed", Value: printer.Dim(fmt.Sprintf("%.2fs", time.Since(startedAt).Seconds()))},
	})

	if failed > 0 && succeeded == 0 {
		return fmt.Errorf("all %d batch theme conversions failed", failed)
	}
	return nil
}
