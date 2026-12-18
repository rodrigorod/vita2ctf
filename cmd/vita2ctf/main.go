package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/vita2ctf/vita2ctf/internal/builder"
	"github.com/vita2ctf/vita2ctf/internal/media"
	"github.com/vita2ctf/vita2ctf/internal/tools"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var verbose bool

	rootCmd := &cobra.Command{
		Use:     "vita2ctf",
		Short:   "Convert PS Vita LiveArea themes into PSP CXMB 6.60/6.61 CTF themes",
		Long:    "vita2ctf parses a PS Vita theme folder (theme.xml), converts wallpapers, icons and audio for the PSP XMB, maps icons via an embedded or custom JSON table, and compiles a .ctf theme via RCOmage, GimConv, and ctftool.",
		Version: version,
		SilenceUsage: true,
	}

	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Enable detailed debug logging")

	rootCmd.AddCommand(newConvertCmd(&verbose))
	rootCmd.AddCommand(newCheckToolsCmd(&verbose))

	return rootCmd
}

func newLogger(verbose bool) *slog.Logger {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: level,
	})
	return slog.New(handler)
}

func newConvertCmd(verbose *bool) *cobra.Command {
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
		Example: `  # Quick test without external PSP binaries (converts images/sounds + mapping)
  vita2ctf convert -i ./my_vita_theme -o ./out_assets --assets-only

  # Full conversion to a PSP 6.61 CXMB .ctf theme
  vita2ctf convert -i ./my_vita_theme -b ./psp_fw_661 -o ./my_theme.ctf --fw-version 661`,
		RunE: func(cmd *cobra.Command, args []string) error {
			logger := newLogger(*verbose)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			p := builder.New(builder.Options{
				InputDir:           inputDir,
				BaseFWDir:          baseFWDir,
				OutputPath:         outputPath,
				MappingPath:        mappingPath,
				FirmwareVersion:    fwVersion,
				AssetsOnly:         assetsOnly,
				KeepTemp:           keepTemp,
				GenerateMonthlyBMP: generateMonthlyBMP,
				BGMToBoot:          bgmToBoot,
				BootClipDuration:   bootDuration,
				ToolsDir:           toolsDir,
				Logger:             logger,
			})

			report, err := p.Run(ctx)
			if err != nil {
				logger.Error("conversion failed", "error", err)
				return err
			}

			printSummary(report)
			return nil
		},
	}

	cmd.Flags().StringVarP(&inputDir, "input", "i", "", "PS Vita theme folder containing theme.xml (required)")
	cmd.Flags().StringVarP(&baseFWDir, "base-fw", "b", "", "Folder with decrypted PSP 6.60/6.61 firmware .rco/.prx files")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Output .ctf file path (or output directory when --assets-only is set)")
	cmd.Flags().BoolVar(&assetsOnly, "assets-only", false, "Stop after media conversion and mapping without invoking PSP RCO/CTF tools")
	cmd.Flags().StringVar(&mappingPath, "mapping", "", "Path to a custom JSON icon/sound mapping file")
	cmd.Flags().BoolVar(&keepTemp, "keep-temp", false, "Keep temporary working directory for debugging")
	cmd.Flags().BoolVar(&generateMonthlyBMP, "monthly-bmp", true, "Generate PSP 01-12.bmp from Vita background pages")
	cmd.Flags().BoolVar(&bgmToBoot, "bgm-to-boot", false, "Convert a short excerpt of Vita BGM into a PSP coldboot sound (snd_boot.vag)")
	cmd.Flags().DurationVar(&bootDuration, "boot-duration", media.DefaultBootClipDuration, "Clip duration when --bgm-to-boot is enabled")
	cmd.Flags().StringVar(&fwVersion, "fw-version", "660", "Target PSP CXMB firmware version for ctftool (660 or 661)")
	cmd.Flags().StringVar(&toolsDir, "tools-dir", "", "Additional directory to search for external CLI tools")

	_ = cmd.MarkFlagRequired("input")

	return cmd
}

func newCheckToolsCmd(verbose *bool) *cobra.Command {
	var toolsDir string

	cmd := &cobra.Command{
		Use:   "check-tools",
		Short: "Check availability of external PSP and audio CLI tools",
		RunE: func(cmd *cobra.Command, args []string) error {
			logger := newLogger(*verbose)
			var extra []string
			if toolsDir != "" {
				extra = append(extra, toolsDir)
			}
			reg := tools.Discover(extra...)

			logger.Debug("searched tool directories", "dirs", reg.SearchDirs)

			fmt.Println("vita2ctf External Tool Check")
			fmt.Println("============================")
			if len(reg.SearchDirs) > 0 {
				fmt.Printf("Local tool folders checked: %v\n", reg.SearchDirs)
			} else {
				fmt.Println("Local tool folders checked: (none found; create ./tools/ to bundle binaries)")
			}
			fmt.Println()

			fmt.Println("[PSP Theme Compilation Tools - required for full .ctf builds]")
			for _, st := range reg.Ordered {
				if st.Spec.Category != "psp" {
					continue
				}
				printToolStatus(st)
			}

			fmt.Println()
			fmt.Println("[Audio Conversion Tools - optional, required for .at9 -> .vag]")
			for _, st := range reg.Ordered {
				if st.Spec.Category != "audio" {
					continue
				}
				printToolStatus(st)
			}

			fmt.Println()
			ctfErr := reg.ValidateCTFBuild()
			audioErr := reg.ValidateAudio()

			if ctfErr == nil {
				fmt.Println("Status: Ready for full .ctf compilation.")
			} else {
				fmt.Println("Status: Missing required PSP tools for full .ctf builds (note: '--assets-only' still works without them).")
			}
			if audioErr == nil {
				fmt.Println("Audio : Ready for .at9 -> .wav -> .vag conversion.")
			} else {
				fmt.Println("Audio : Audio conversion tools incomplete (SFX/coldboot conversion will be skipped).")
			}

			if ctfErr != nil {
				return fmt.Errorf("one or more required PSP build tools are missing")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&toolsDir, "tools-dir", "", "Additional directory to search for external CLI tools")
	return cmd
}

func printToolStatus(st tools.ToolStatus) {
	if st.Found {
		fmt.Printf("  [OK]       %-14s -> %s (%s)\n", st.Spec.DisplayName, st.Path, st.Source)
		return
	}
	if st.Spec.HasBuiltinFallb {
		fmt.Printf("  [BUILT-IN] %-14s -> %s\n", st.Spec.DisplayName, st.Spec.BuiltinNote)
		return
	}
	fmt.Printf("  [MISSING]  %-14s - %s\n", st.Spec.DisplayName, st.Spec.RequiredFor)
	fmt.Printf("             Hint: %s\n", st.Spec.DownloadHint)
}

func printSummary(r *builder.BuildReport) {
	fmt.Println()
	if r.AssetsOnly {
		fmt.Printf("Assets conversion complete: %s\n", r.OutputPath)
	} else {
		fmt.Printf("CTF theme built: %s\n", r.OutputPath)
	}
	if r.ThemeTitle != "" {
		fmt.Printf("  Theme       : %s", r.ThemeTitle)
		if r.ThemeProvider != "" {
			fmt.Printf(" (by %s)", r.ThemeProvider)
		}
		fmt.Println()
	}
	fmt.Printf("  Wallpapers  : %d converted (480x272 PNG & BMP)\n", len(r.WallpapersPNG))
	if r.MonthlyBMPPath != "" {
		fmt.Printf("  01-12.bmp   : %s\n", r.MonthlyBMPPath)
	}
	fmt.Printf("  Icons       : %d mapped & resized (32-bit PNG)\n", len(r.Icons))
	fmt.Printf("  Sounds      : %d converted (.vag)\n", len(r.Sounds))
	if len(r.ModifiedRCOs) > 0 {
		fmt.Printf("  Modified RCO: %v\n", r.ModifiedRCOs)
	}
	if len(r.SkippedWarnings) > 0 {
		fmt.Printf("  Warnings    : %d (use -v for details)\n", len(r.SkippedWarnings))
	}
	if r.TempDir != "" {
		fmt.Printf("  Temp dir    : %s\n", r.TempDir)
	}
}
