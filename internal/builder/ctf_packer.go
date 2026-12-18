package builder

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vita2ctf/vita2ctf/internal/media"
)

const (
	// CXMBMagic660 is the CXMB header magic for PSP 6.60 custom firmware.
	CXMBMagic660 uint32 = 0xDEAD0660
	// CXMBMagic661 is the CXMB header magic for PSP 6.61 custom firmware.
	CXMBMagic661 uint32 = 0xDEAD0661

	// CTFHeaderEntrySize is sizeof(CtfHeader) in CXMB: char name[64] + uint32 start + uint32 size.
	CTFHeaderEntrySize = 72
	// CTFMaxSingleFileSize matches CXMB_MAX_FILE_SIZE (2 MiB) from CXMB ctf.c.
	CTFMaxSingleFileSize = 0x00200000
)

// cxmbFolders matches the exact folder order scanned by CXMB (PSP-Archive/CXMB ctf.c).
var cxmbFolders = []string{
	"/data/cert",
	"/dic",
	"/font",
	"/kd",
	"/kd/resource",
	"/vsh/etc",
	"/vsh/module",
	"/vsh/resource",
}

// cxmbSupportedExts matches the exact file extensions supported by CXMB.
var cxmbSupportedExts = map[string]bool{
	".prx":   true,
	".rco":   true,
	".bmp":   true,
	".pmf":   true,
	".res":   true,
	".pgf":   true,
	".bwfon": true,
	".rsc":   true,
	".dat":   true,
	".img":   true,
	".bin":   true,
	".cet":   true,
	".dic":   true,
}

// CTFPackOptions controls native Go CXMB .ctf archive creation.
type CTFPackOptions struct {
	StageDir        string
	OutputPath      string
	FirmwareVersion string // "660" or "661"
	ThemeTitle      string
	ProductID       string
	ThemeVersion    string
	PreviewImage    string // optional wallpaper/preview image path resized to 300x170 BMP in PTF Category 0
	WallpaperBMP    string // optional 480x272 24-bit BMP embedded in PTF Category 1 as the XMB wallpaper
}

// CTFEntry mirrors CXMB's packed CtfHeader struct (72 bytes).
type CTFEntry struct {
	Name  string
	Start uint32
	Size  uint32
}

// CTFInfo contains parsed header metadata and index entries from a .ctf file.
type CTFInfo struct {
	Magic          uint32
	Signature      [4]byte
	FileCount      uint32
	PTFSectionSize uint32
	Entries        []CTFEntry
}

// CXMBMagicForVersion returns the CXMB firmware magic word for 660 or 661.
func CXMBMagicForVersion(fw string) (uint32, string, error) {
	switch strings.TrimSpace(strings.ReplaceAll(fw, ".", "")) {
	case "", "660":
		return CXMBMagic660, "6.60", nil
	case "661":
		return CXMBMagic661, "6.61", nil
	default:
		return 0, "", fmt.Errorf("unsupported PSP firmware version %q (supported: 660, 661)", fw)
	}
}

// PackNativeCTF builds a CXMB-compatible 6.60/6.61 .ctf file directly in pure Go,
// following the binary layout loaded by PSP-Archive/CXMB (main.c / ctf.c).
func PackNativeCTF(opts CTFPackOptions) (*CTFInfo, error) {
	magic, pspVerStr, err := CXMBMagicForVersion(opts.FirmwareVersion)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(opts.ThemeTitle)
	if title == "" {
		title = "vita2ctf Theme"
	}
	productID := strings.TrimSpace(opts.ProductID)
	if productID == "" {
		productID = sanitizeSlug(title)
		if productID == "" {
			productID = "vita2ctf_theme"
		}
	}
	themeVer := strings.TrimSpace(opts.ThemeVersion)
	if themeVer == "" {
		themeVer = "1.00"
	}

	// Build PTF v1.0 preview + wallpaper section (bytes 0x000..ptfSectionSize).
	ptfSection, err := buildPTFPreviewSection(title, productID, pspVerStr, themeVer, opts.PreviewImage, opts.WallpaperBMP)
	if err != nil {
		return nil, fmt.Errorf("build PTF preview header: %w", err)
	}
	ptfSectionSize := uint32(len(ptfSection))

	var out bytes.Buffer
	out.Write(ptfSection)

	// Collect and pack staged flash0 files in deterministic CXMB order.
	var entries []CTFEntry
	for _, folder := range cxmbFolders {
		diskDir := filepath.Join(opts.StageDir, filepath.FromSlash(strings.TrimPrefix(folder, "/")))
		dirEntries, err := os.ReadDir(diskDir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read staged folder %q: %w", diskDir, err)
		}

		// Ensure deterministic alphabetical order.
		sort.Slice(dirEntries, func(i, j int) bool {
			return dirEntries[i].Name() < dirEntries[j].Name()
		})

		for _, de := range dirEntries {
			if de.IsDir() || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			ext := strings.ToLower(filepath.Ext(de.Name()))
			if !cxmbSupportedExts[ext] {
				continue
			}

			virtualName := folder + "/" + de.Name()
			if len(virtualName) >= 64 {
				return nil, fmt.Errorf("CXMB entry path %q exceeds 63-byte CtfHeader limit", virtualName)
			}

			fullPath := filepath.Join(diskDir, de.Name())
			payload, err := os.ReadFile(fullPath)
			if err != nil {
				return nil, fmt.Errorf("read staged file %q: %w", fullPath, err)
			}
			if len(payload) == 0 {
				continue
			}
			if len(payload) >= CTFMaxSingleFileSize {
				return nil, fmt.Errorf("staged file %q (%d bytes) exceeds CXMB 2 MiB single-file limit", virtualName, len(payload))
			}

			startOffset := uint32(out.Len())
			out.Write(payload)
			entries = append(entries, CTFEntry{
				Name:  virtualName,
				Start: startOffset,
				Size:  uint32(len(payload)),
			})
		}
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("no packable PSP theme files (.rco, .bmp, .prx, ...) found in %q", opts.StageDir)
	}

	// Serialize trailing CtfHeader table (72 bytes per entry).
	var tableBuf bytes.Buffer
	for _, e := range entries {
		var nameField [64]byte
		copy(nameField[:63], e.Name)
		tableBuf.Write(nameField[:])
		_ = binary.Write(&tableBuf, binary.LittleEndian, e.Start)
		_ = binary.Write(&tableBuf, binary.LittleEndian, e.Size)
	}
	tableBytes := tableBuf.Bytes()
	sum := sha1.Sum(tableBytes)
	out.Write(tableBytes)

	// Patch CXMB header fields at 0x10..0x1F inside the PTF header (matching CXMB ctf.c).
	finalBytes := out.Bytes()
	binary.LittleEndian.PutUint32(finalBytes[0x10:0x14], magic)
	copy(finalBytes[0x14:0x18], sum[:4])
	binary.LittleEndian.PutUint32(finalBytes[0x18:0x1C], uint32(len(entries)))
	binary.LittleEndian.PutUint32(finalBytes[0x1C:0x20], ptfSectionSize)

	if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0o755); err != nil {
		return nil, fmt.Errorf("create output dir for %q: %w", opts.OutputPath, err)
	}
	if err := os.WriteFile(opts.OutputPath, finalBytes, 0o644); err != nil {
		return nil, fmt.Errorf("write CTF %q: %w", opts.OutputPath, err)
	}

	var sig [4]byte
	copy(sig[:], sum[:4])
	return &CTFInfo{
		Magic:          magic,
		Signature:      sig,
		FileCount:      uint32(len(entries)),
		PTFSectionSize: ptfSectionSize,
		Entries:        entries,
	}, nil
}

// ReadCTFInfo parses and validates a CXMB .ctf file using the exact algorithm from CXMB main.c.
func ReadCTFInfo(ctfPath string) (*CTFInfo, error) {
	raw, err := os.ReadFile(ctfPath)
	if err != nil {
		return nil, err
	}
	if len(raw) < 0x120 {
		return nil, fmt.Errorf("CTF file %q too small (%d bytes)", ctfPath, len(raw))
	}
	if string(raw[0:4]) != "\x00PTF" {
		return nil, fmt.Errorf("CTF file %q missing PTF magic header", ctfPath)
	}

	magic := binary.LittleEndian.Uint32(raw[0x10:0x14])
	var sig [4]byte
	copy(sig[:], raw[0x14:0x18])
	fileCount := binary.LittleEndian.Uint32(raw[0x18:0x1C])
	ptfSize := binary.LittleEndian.Uint32(raw[0x1C:0x20])

	tableSize := int(fileCount) * CTFHeaderEntrySize
	if fileCount == 0 || tableSize > len(raw)-int(ptfSize) {
		return nil, fmt.Errorf("invalid CTF header table size (count=%d, total=%d)", fileCount, len(raw))
	}

	tableStart := len(raw) - tableSize
	tableBytes := raw[tableStart:]
	sum := sha1.Sum(tableBytes)
	if !bytes.Equal(sum[:4], sig[:]) {
		return nil, fmt.Errorf("CTF header SHA-1 signature mismatch: header=%x computed=%x", sig[:], sum[:4])
	}

	entries := make([]CTFEntry, 0, fileCount)
	for i := 0; i < int(fileCount); i++ {
		off := i * CTFHeaderEntrySize
		nameRaw := tableBytes[off : off+64]
		if idx := bytes.IndexByte(nameRaw, 0); idx >= 0 {
			nameRaw = nameRaw[:idx]
		}
		start := binary.LittleEndian.Uint32(tableBytes[off+64 : off+68])
		size := binary.LittleEndian.Uint32(tableBytes[off+68 : off+72])
		entries = append(entries, CTFEntry{
			Name:  string(nameRaw),
			Start: start,
			Size:  size,
		})
	}

	return &CTFInfo{
		Magic:          magic,
		Signature:      sig,
		FileCount:      fileCount,
		PTFSectionSize: ptfSize,
		Entries:        entries,
	}, nil
}

// buildPTFPreviewSection generates a valid Sony PTF v1.0 header + Category 0 (preview)
// and optional Category 1 (480x272 24-bit BMP wallpaper).
func buildPTFPreviewSection(title, productID, pspVer, themeVer, previewImgPath, wallpaperBMPPath string) ([]byte, error) {
	header := make([]byte, 0x120)

	// 0x00..0x07: PTF v1.0 magic (\x00PTF\x00\x01\x00\x00)
	copy(header[0x00:0x08], []byte{0x00, 'P', 'T', 'F', 0x00, 0x01, 0x00, 0x00})
	// 0x20..0x87: Theme title (kept after 0x10..0x1F reserved for CXMB magic/sig/count/ptf_size)
	copy(header[0x20:0x87], []byte(title))
	// 0x88..0xB7: Product ID / filename (48 bytes)
	copy(header[0x88:0xB7], []byte(productID))
	// 0xB8..0xBF: PSP version string (8 bytes)
	copy(header[0xB8:0xBF], []byte(pspVer))
	// 0xC0..0xC7: Theme version string (8 bytes)
	copy(header[0xC0:0xC7], []byte(themeVer))
	// 0xC8..0xCB: PTF header constant (8)
	binary.LittleEndian.PutUint32(header[0xC8:0xCC], 8)
	// 0x100..0x103: Category 0 offset (0x120)
	binary.LittleEndian.PutUint32(header[0x100:0x104], 0x120)

	var wallpaperRaw []byte
	if wallpaperBMPPath != "" && fileExists(wallpaperBMPPath) {
		if data, err := os.ReadFile(wallpaperBMPPath); err == nil && len(data) > 54 {
			wallpaperRaw = data
		}
	}

	// Build Category 0 items (preview BMP 300x170 if available + background_mode).
	var cat0Items bytes.Buffer
	itemCount := uint16(0)

	if previewImgPath != "" && fileExists(previewImgPath) {
		if bmpBytes, err := encodePreviewBMP300x170(previewImgPath); err == nil {
			appendPTFItem(&cat0Items, 0, 4, true, bmpBytes) // item 0, type 4 (BMP), zlib compressed
			itemCount++
		}
	}

	// Category 0, item 2: background_mode (1 = custom wallpaper from Category 1, 0 = original XMB wave).
	var bgMode [4]byte
	if len(wallpaperRaw) > 0 {
		binary.LittleEndian.PutUint32(bgMode[:], 1)
	}
	appendPTFItem(&cat0Items, 2, 5, false, bgMode[:])
	itemCount++

	// Category 0 32-byte object header.
	cat0Header := make([]byte, 0x20)
	binary.LittleEndian.PutUint16(cat0Header[0:2], 0)
	binary.LittleEndian.PutUint16(cat0Header[2:4], itemCount)
	binary.LittleEndian.PutUint32(cat0Header[4:8], uint32(cat0Items.Len()))
	binary.LittleEndian.PutUint32(cat0Header[8:12], 0x140) // start of item payload (0x120 + 0x20)

	var section bytes.Buffer
	section.Write(header)
	section.Write(cat0Header)
	section.Write(cat0Items.Bytes())

	// Optional Category 1: actual 480x272 24-bit BMP wallpaper displayed on PSP XMB.
	if len(wallpaperRaw) > 0 {
		cat1Offset := uint32(section.Len())
		var cat1Items bytes.Buffer
		appendPTFItem(&cat1Items, 0, 4, true, wallpaperRaw) // item 0, type 4 (BMP), zlib compressed

		cat1Header := make([]byte, 0x20)
		binary.LittleEndian.PutUint16(cat1Header[0:2], 1)
		binary.LittleEndian.PutUint16(cat1Header[2:4], 1)
		binary.LittleEndian.PutUint32(cat1Header[4:8], uint32(cat1Items.Len()))
		binary.LittleEndian.PutUint32(cat1Header[8:12], cat1Offset+0x20)

		section.Write(cat1Header)
		section.Write(cat1Items.Bytes())

		// Patch Category 1 pointer at 0x104 inside the PTF header.
		out := section.Bytes()
		binary.LittleEndian.PutUint32(out[0x104:0x108], cat1Offset)
	}

	// Align total PTF section to 16 bytes for clean CTF payload start.
	for section.Len()%16 != 0 {
		section.WriteByte(0)
	}
	return section.Bytes(), nil
}

func appendPTFItem(dst *bytes.Buffer, subIdx uint16, fileType uint16, compress bool, raw []byte) {
	uncompSize := uint32(len(raw))
	payload := raw
	compMode := uint16(0)

	if compress {
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		payload = zbuf.Bytes()
		compMode = 2
	}

	// 4-byte align item payload.
	if rem := len(payload) % 4; rem != 0 {
		pad := make([]byte, 4-rem)
		payload = append(payload, pad...)
	}

	itemHdr := make([]byte, 0x20)
	binary.LittleEndian.PutUint16(itemHdr[0:2], subIdx)
	binary.LittleEndian.PutUint16(itemHdr[2:4], 0)
	binary.LittleEndian.PutUint16(itemHdr[4:6], fileType)
	binary.LittleEndian.PutUint16(itemHdr[6:8], compMode)
	binary.LittleEndian.PutUint32(itemHdr[8:12], uint32(len(payload)))
	binary.LittleEndian.PutUint32(itemHdr[12:16], uncompSize)

	dst.Write(itemHdr)
	dst.Write(payload)
}

func encodePreviewBMP300x170(imgPath string) ([]byte, error) {
	src, err := media.LoadImage(imgPath)
	if err != nil {
		return nil, err
	}
	resized := media.ResizeNRGBA(src, 300, 170)
	tmpFile, err := os.CreateTemp("", "vita2ctf-preview-*.bmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmpPath)

	if err := media.WriteBMP24(tmpPath, resized); err != nil {
		return nil, err
	}
	return os.ReadFile(tmpPath)
}
