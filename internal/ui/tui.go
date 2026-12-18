package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// ANSI color codes.
const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiBlue    = "\x1b[34m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
	ansiWhite   = "\x1b[97m"
	ansiGray    = "\x1b[90m"
)

// Printer renders clean, cross-platform terminal UI elements (banners, step rows, tables, summary cards).
type Printer struct {
	Out   io.Writer
	Color bool
}

// New creates a Printer writing to out with automatic TTY / NO_COLOR detection.
func New(out *os.File) *Printer {
	color := false
	if os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" {
		color = enableVirtualTerminal(out)
	}
	return &Printer{
		Out:   out,
		Color: color,
	}
}

func (p *Printer) paint(code, s string) string {
	if !p.Color || code == "" {
		return s
	}
	return code + s + ansiReset
}

func (p *Printer) Bold(s string) string   { return p.paint(ansiBold+ansiWhite, s) }
func (p *Printer) Dim(s string) string    { return p.paint(ansiGray, s) }
func (p *Printer) Cyan(s string) string   { return p.paint(ansiCyan, s) }
func (p *Printer) Green(s string) string  { return p.paint(ansiGreen, s) }
func (p *Printer) Yellow(s string) string { return p.paint(ansiYellow, s) }
func (p *Printer) Red(s string) string    { return p.paint(ansiRed, s) }
func (p *Printer) Accent(s string) string { return p.paint(ansiBold+ansiRed, s) }

// Banner prints the compact vita2ctf header.
func (p *Printer) Banner(version, subtitle string) {
	logo := p.Bold("vita") + p.Accent("2") + p.Bold("ctf")
	ver := p.Dim(" " + version)
	fmt.Fprintf(p.Out, "\n  %s%s  %s\n", logo, ver, p.Dim("·  "+subtitle))
	fmt.Fprintf(p.Out, "  %s\n\n", p.Dim(strings.Repeat("─", 56)))
}

// Section prints a bold section header.
func (p *Printer) Section(title string) {
	fmt.Fprintf(p.Out, "  %s\n", p.Bold(title))
}

// StepDone prints a completed pipeline step with an optional detail and duration.
func (p *Printer) StepDone(step, detail string, d time.Duration) {
	icon := p.Green("✓")
	dur := ""
	if d > 0 {
		dur = " " + p.Dim(formatDuration(d))
	}
	if detail != "" {
		fmt.Fprintf(p.Out, "  %s %-26s %s%s\n", icon, step, p.Dim(detail), dur)
		return
	}
	fmt.Fprintf(p.Out, "  %s %s%s\n", icon, step, dur)
}

// StepWarn prints a non-fatal warning row.
func (p *Printer) StepWarn(msg string) {
	fmt.Fprintf(p.Out, "  %s %s\n", p.Yellow("⚠"), p.Yellow(msg))
}

// StepError prints a clean error block.
func (p *Printer) StepError(err error) {
	fmt.Fprintf(p.Out, "\n  %s %s\n", p.Red("✗ Error:"), err.Error())
}

// ToolRow renders a single row in the check-tools table.
func (p *Printer) ToolRow(status, name, detail, hint string) {
	var badge string
	switch status {
	case "ok":
		badge = p.Green("● OK      ")
	case "builtin":
		badge = p.Cyan("◆ BUILT-IN")
	case "optional":
		badge = p.Dim("○ OPTIONAL")
	default:
		badge = p.Red("✗ MISSING ")
	}
	fmt.Fprintf(p.Out, "  %s  %-14s  %s\n", badge, p.Bold(name), p.Dim(detail))
	if hint != "" {
		fmt.Fprintf(p.Out, "                              %s %s\n", p.Yellow("↳"), hint)
	}
}

// KV represents a key-value row in a summary card.
type KV struct {
	Key   string
	Value string
}

// Card renders a rounded Unicode summary card.
func (p *Printer) Card(title string, rows []KV) {
	const innerWidth = 56
	topBorder := "╭─ " + title + " " + strings.Repeat("─", max(2, innerWidth-len(title)-3)) + "╮"
	botBorder := "╰" + strings.Repeat("─", innerWidth) + "╯"

	fmt.Fprintf(p.Out, "\n  %s\n", p.Cyan(topBorder))
	for _, r := range rows {
		fmt.Fprintf(p.Out, "  %s  %-14s %s\n", p.Cyan("│"), p.Dim(r.Key), r.Value)
	}
	fmt.Fprintf(p.Out, "  %s\n\n", p.Cyan(botBorder))
}

// HumanBytes formats a byte count into a readable string (e.g. "1.34 MB").
func HumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("(%dms)", d.Milliseconds())
	}
	return fmt.Sprintf("(%.2fs)", d.Seconds())
}
