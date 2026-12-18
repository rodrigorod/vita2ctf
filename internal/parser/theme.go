package parser

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Color represents an RGBA color parsed from PS Vita theme.xml ARGB hex notation (e.g. "ff112233").
type Color struct {
	Raw string
	R   uint8
	G   uint8
	B   uint8
	A   uint8
}

// HexRGB returns the color formatted as "#RRGGBB".
func (c Color) HexRGB() string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// ParseColor parses Vita ARGB (AARRGGBB), RGB (RRGGBB), 0x-prefixed, or #-prefixed hex strings.
func ParseColor(raw string) (Color, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Color{}, nil
	}
	clean := strings.TrimPrefix(s, "#")
	clean = strings.TrimPrefix(clean, "0x")
	clean = strings.TrimPrefix(clean, "0X")

	switch len(clean) {
	case 6:
		v, err := strconv.ParseUint(clean, 16, 32)
		if err != nil {
			return Color{Raw: s}, fmt.Errorf("invalid RGB color %q: %w", raw, err)
		}
		return Color{
			Raw: s,
			A:   0xFF,
			R:   uint8((v >> 16) & 0xFF),
			G:   uint8((v >> 8) & 0xFF),
			B:   uint8(v & 0xFF),
		}, nil
	case 8:
		v, err := strconv.ParseUint(clean, 16, 32)
		if err != nil {
			return Color{Raw: s}, fmt.Errorf("invalid ARGB color %q: %w", raw, err)
		}
		return Color{
			Raw: s,
			A:   uint8((v >> 24) & 0xFF),
			R:   uint8((v >> 16) & 0xFF),
			G:   uint8((v >> 8) & 0xFF),
			B:   uint8(v & 0xFF),
		}, nil
	default:
		return Color{Raw: s}, fmt.Errorf("unsupported color format %q (expected 6 or 8 hex digits)", raw)
	}
}

// Theme represents a fully parsed PS Vita LiveArea theme.
type Theme struct {
	RootDir    string
	FormatVer  string
	PackageVer string

	Info        ThemeInfo
	StartScreen StartScreen
	InfoBar     InfoBar
	Backgrounds []Background
	Icons       map[string]string // keyed by XML element tag (e.g. "m_settings", "m_camera", "m_noticeFilePath")
	BGMPath     string            // resolved path to BGM (.at9 / .wav) if defined
	SFX         map[string]string // keyed by logical SFX ID (e.g. "decide", "cancel", "cursor", "option", "boot")
}

// ThemeInfo holds metadata from InfomationProperty.
type ThemeInfo struct {
	Title        string
	Provider     string
	ContentVer   string
	HomePreview  string
	StartPreview string
	PackageImage string
}

// StartScreen holds lock screen properties from StartScreenProperty.
type StartScreen struct {
	ImagePath         string
	DateLayout        int
	DateColor         Color
	NotifyBgColor     Color
	NotifyBorderColor Color
	NotifyFontColor   Color
}

// InfoBar holds top bar styling and notification icons from InfomationBarProperty.
type InfoBar struct {
	BarColor        Color
	IndicatorColor  Color
	NoticeFontColor Color
	NoticeGlowColor Color
	NoticeIcon      string
	NoNoticeIcon    string
}

// Background holds a single LiveArea page background entry from BackgroundParam.
type Background struct {
	Index         int
	ImagePath     string
	ThumbnailPath string
	WaveType      int
	FontColor     Color
	FontShadow    bool
}

// --- Raw XML mapping structs ---

type xmlTheme struct {
	XMLName    xml.Name `xml:"theme"`
	FormatVer  string   `xml:"format-ver,attr"`
	PackageVer string   `xml:"package,attr"`

	HomeProperty           xmlHomeProperty       `xml:"HomeProperty"`
	InfomationBarProperty  *xmlInfoBarProperty   `xml:"InfomationBarProperty"`
	InformationBarProperty *xmlInfoBarProperty   `xml:"InformationBarProperty"`
	InfomationProperty     *xmlInfoProperty      `xml:"InfomationProperty"`
	InformationProperty    *xmlInfoProperty      `xml:"InformationProperty"`
	StartScreenProperty    xmlStartScreenProp    `xml:"StartScreenProperty"`
	SoundProperty          *xmlSoundProperty     `xml:"SoundProperty"`
}

type xmlHomeProperty struct {
	BgParam       xmlBgParamList      `xml:"m_bgParam"`
	BgImg         []string            `xml:"bg_img"` // fallback shorthand seen in some custom themes
	BGMFilePath   string              `xml:"m_bgmFilePath"`
	OtherElements []xmlGenericElement `xml:",any"`
}

type xmlBgParamList struct {
	Backgrounds []xmlBackgroundParam `xml:"BackgroundParam"`
}

type xmlBackgroundParam struct {
	ImageFilePath     string `xml:"m_imageFilePath"`
	BgImg             string `xml:"bg_img"`
	ThumbnailFilePath string `xml:"m_thumbnailFilePath"`
	WaveType          int    `xml:"m_waveType"`
	FontColor         string `xml:"m_fontColor"`
	FontShadow        string `xml:"m_fontShadow"`
}

type xmlGenericElement struct {
	XMLName      xml.Name
	IconFilePath string `xml:"m_iconFilePath"`
	FilePath     string `xml:"m_filePath"`
}

type xmlInfoBarProperty struct {
	BarColor          string `xml:"m_barColor"`
	IndicatorColor    string `xml:"m_indicatorColor"`
	NoticeFontColor   string `xml:"m_noticeFontColor"`
	NoticeGlowColor   string `xml:"m_noticeGlowColor"`
	NoticeFilePath    string `xml:"m_noticeFilePath"`
	NewNoticeFilePath string `xml:"m_newNoticeFilePath"`
	NoNoticePath      string `xml:"m_noNoticeFilePath"`
}

type xmlInfoProperty struct {
	ContentVer   string           `xml:"m_contentVer"`
	HomePreview  string           `xml:"m_homePreviewFilePath"`
	StartPreview string           `xml:"m_startPreviewFilePath"`
	PackageImage string           `xml:"m_packageImageFilePath"`
	Title        xmlLocalizedText `xml:"m_title"`
	Provider     xmlLocalizedText `xml:"m_provider"`
}

type xmlLocalizedText struct {
	Default string `xml:"m_default"`
	En      string `xml:"m_en"`
	Fr      string `xml:"m_fr"`
}

func (l xmlLocalizedText) Best() string {
	for _, s := range []string{l.Default, l.En, l.Fr} {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

type xmlStartScreenProp struct {
	FilePath          string `xml:"m_filePath"`
	DateColor         string `xml:"m_dateColor"`
	DateLayout        int    `xml:"m_dateLayout"`
	NotifyBgColor     string `xml:"m_notifyBgColor"`
	NotifyBorderColor string `xml:"m_notifyBorderColor"`
	NotifyFontColor   string `xml:"m_notifyFontColor"`
}

type xmlSoundProperty struct {
	BGM    string `xml:"m_bgmFilePath"`
	Cursor string `xml:"m_cursor"`
	Decide string `xml:"m_decide"`
	Cancel string `xml:"m_cancel"`
	Option string `xml:"m_option"`
	Boot   string `xml:"m_boot"`
}

// ParseThemeDir reads and parses theme.xml from a PS Vita theme folder.
func ParseThemeDir(themeDir string) (*Theme, error) {
	absDir, err := filepath.Abs(themeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve theme directory %q: %w", themeDir, err)
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, fmt.Errorf("access theme directory %q: %w", absDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("theme path %q is not a directory", absDir)
	}

	xmlPath := filepath.Join(absDir, "theme.xml")
	f, err := os.Open(xmlPath)
	if err != nil {
		return nil, fmt.Errorf("open theme.xml in %q: %w", absDir, err)
	}
	defer f.Close()

	return ParseThemeXML(f, absDir)
}

// ParseThemeXML parses theme.xml content from an io.Reader, resolving relative asset paths against rootDir.
func ParseThemeXML(r io.Reader, rootDir string) (*Theme, error) {
	rawBytes, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read theme.xml: %w", err)
	}
	// Strip UTF-8 BOM if present (common in Windows-edited Vita themes).
	rawBytes = bytes.TrimPrefix(rawBytes, []byte{0xEF, 0xBB, 0xBF})
	// Some community theme generators (e.g. Vita Theme Builder) prepend a malformed
	// pseudo-PI line like `<?THIS THEME WAS GENERATED...>` before `<?xml ...?>` or `<theme`.
	if idx := bytes.Index(rawBytes, []byte("<?xml")); idx > 0 {
		rawBytes = rawBytes[idx:]
	} else if idx := bytes.Index(rawBytes, []byte("<theme")); idx > 0 {
		rawBytes = rawBytes[idx:]
	}

	var raw xmlTheme
	if err := xml.Unmarshal(rawBytes, &raw); err != nil {
		return nil, fmt.Errorf("parse theme.xml: %w", err)
	}

	theme := &Theme{
		RootDir:    rootDir,
		FormatVer:  strings.TrimSpace(raw.FormatVer),
		PackageVer: strings.TrimSpace(raw.PackageVer),
		Icons:      make(map[string]string),
		SFX:        make(map[string]string),
	}

	// Metadata (handle Sony's "InfomationProperty" typo and corrected spelling).
	infoProp := raw.InfomationProperty
	if infoProp == nil {
		infoProp = raw.InformationProperty
	}
	if infoProp != nil {
		theme.Info = ThemeInfo{
			Title:        infoProp.Title.Best(),
			Provider:     infoProp.Provider.Best(),
			ContentVer:   strings.TrimSpace(infoProp.ContentVer),
			HomePreview:  resolveAssetPath(rootDir, infoProp.HomePreview),
			StartPreview: resolveAssetPath(rootDir, infoProp.StartPreview),
			PackageImage: resolveAssetPath(rootDir, infoProp.PackageImage),
		}
	}

	// Start screen.
	ss := raw.StartScreenProperty
	theme.StartScreen = StartScreen{
		ImagePath:         resolveAssetPath(rootDir, ss.FilePath),
		DateLayout:        ss.DateLayout,
		DateColor:         mustOrRawColor(ss.DateColor),
		NotifyBgColor:     mustOrRawColor(ss.NotifyBgColor),
		NotifyBorderColor: mustOrRawColor(ss.NotifyBorderColor),
		NotifyFontColor:   mustOrRawColor(ss.NotifyFontColor),
	}

	// Info bar (handle Sony's "InfomationBarProperty" typo and corrected spelling).
	barProp := raw.InfomationBarProperty
	if barProp == nil {
		barProp = raw.InformationBarProperty
	}
	if barProp != nil {
		noticeRel := barProp.NoticeFilePath
		if strings.TrimSpace(noticeRel) == "" {
			noticeRel = barProp.NewNoticeFilePath
		}
		noticePath := resolveAssetPath(rootDir, noticeRel)
		noNoticePath := resolveAssetPath(rootDir, barProp.NoNoticePath)
		theme.InfoBar = InfoBar{
			BarColor:        mustOrRawColor(barProp.BarColor),
			IndicatorColor:  mustOrRawColor(barProp.IndicatorColor),
			NoticeFontColor: mustOrRawColor(barProp.NoticeFontColor),
			NoticeGlowColor: mustOrRawColor(barProp.NoticeGlowColor),
			NoticeIcon:      noticePath,
			NoNoticeIcon:    noNoticePath,
		}
		if noticePath != "" {
			theme.Icons["m_noticeFilePath"] = noticePath
		}
		if noNoticePath != "" {
			theme.Icons["m_noNoticeFilePath"] = noNoticePath
		}
	}

	// Backgrounds from BackgroundParam.
	for i, bg := range raw.HomeProperty.BgParam.Backgrounds {
		imgRel := strings.TrimSpace(bg.ImageFilePath)
		if imgRel == "" {
			imgRel = strings.TrimSpace(bg.BgImg)
		}
		imgPath := resolveAssetPath(rootDir, imgRel)
		if imgPath == "" {
			continue
		}
		theme.Backgrounds = append(theme.Backgrounds, Background{
			Index:         i,
			ImagePath:     imgPath,
			ThumbnailPath: resolveAssetPath(rootDir, bg.ThumbnailFilePath),
			WaveType:      bg.WaveType,
			FontColor:     mustOrRawColor(bg.FontColor),
			FontShadow:    parseBoolString(bg.FontShadow),
		})
	}
	// Shorthand <bg_img> fallback directly under HomeProperty.
	for _, rel := range raw.HomeProperty.BgImg {
		imgPath := resolveAssetPath(rootDir, rel)
		if imgPath == "" {
			continue
		}
		theme.Backgrounds = append(theme.Backgrounds, Background{
			Index:     len(theme.Backgrounds),
			ImagePath: imgPath,
		})
	}

	// HomeProperty icons (dynamically captures all standard and custom <m_*> elements).
	for _, elem := range raw.HomeProperty.OtherElements {
		rel := strings.TrimSpace(elem.IconFilePath)
		if rel == "" {
			rel = strings.TrimSpace(elem.FilePath)
		}
		if rel == "" {
			continue
		}
		resolved := resolveAssetPath(rootDir, rel)
		if resolved != "" {
			theme.Icons[elem.XMLName.Local] = resolved
		}
	}

	// Audio: BGM & optional SoundProperty SFX.
	if bgm := resolveAssetPath(rootDir, raw.HomeProperty.BGMFilePath); bgm != "" {
		theme.BGMPath = bgm
	}
	if sp := raw.SoundProperty; sp != nil {
		if theme.BGMPath == "" && strings.TrimSpace(sp.BGM) != "" {
			theme.BGMPath = resolveAssetPath(rootDir, sp.BGM)
		}
		addSFX := func(id, rel string) {
			if p := resolveAssetPath(rootDir, rel); p != "" {
				theme.SFX[id] = p
			}
		}
		addSFX("cursor", sp.Cursor)
		addSFX("decide", sp.Decide)
		addSFX("cancel", sp.Cancel)
		addSFX("option", sp.Option)
		addSFX("boot", sp.Boot)
	}

	return theme, nil
}

// resolveAssetPath normalizes slashes and joins a relative XML asset path against rootDir,
// blocking directory traversal attempts outside rootDir.
func resolveAssetPath(rootDir, rel string) string {
	cleanRel := strings.TrimSpace(rel)
	if cleanRel == "" {
		return ""
	}
	// Normalize Windows/Unix separators from XML.
	cleanRel = strings.ReplaceAll(cleanRel, "\\", "/")
	cleanRel = strings.TrimPrefix(cleanRel, "/")
	cleanRel = filepath.Clean(filepath.FromSlash(cleanRel))
	if cleanRel == "." || cleanRel == "" || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return ""
	}
	if rootDir == "" {
		return cleanRel
	}
	return filepath.Join(rootDir, cleanRel)
}

func mustOrRawColor(raw string) Color {
	c, err := ParseColor(raw)
	if err != nil {
		return Color{Raw: strings.TrimSpace(raw)}
	}
	return c
}

func parseBoolString(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s == "1" || s == "true" || s == "yes"
}
