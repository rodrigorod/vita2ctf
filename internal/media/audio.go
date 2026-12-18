package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultBootClipDuration is the default length when converting a Vita BGM track into a PSP coldboot sound.
const DefaultBootClipDuration = 4 * time.Second

// DefaultBootFadeOut is the fade-out tail applied to trimmed boot clips to prevent audio clicks.
const DefaultBootFadeOut = 500 * time.Millisecond

// AudioConverter wraps external CLI tools to convert PS Vita audio (.at9/.wav) into PSP .vag files.
type AudioConverter struct {
	VgmstreamPath string
	At9ToolPath   string
	Wav2VagPath   string
	RCOmagePath   string // fallback WAV -> VAG encoder via `rcomage vagenc`
	Logger        *slog.Logger
}

func (a *AudioConverter) log() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.Default()
}

// CanDecodeAT9 reports whether at least one AT9-to-WAV decoder binary is configured.
func (a *AudioConverter) CanDecodeAT9() bool {
	return strings.TrimSpace(a.VgmstreamPath) != "" || strings.TrimSpace(a.At9ToolPath) != ""
}

// CanEncodeVAG reports whether wav2vag or rcomage (vagenc) is configured.
func (a *AudioConverter) CanEncodeVAG() bool {
	return strings.TrimSpace(a.Wav2VagPath) != "" || strings.TrimSpace(a.RCOmagePath) != ""
}

// DecodeAT9ToWAV decodes a PS Vita .at9 file into a PCM .wav file.
// If srcPath already has a .wav extension, it is copied directly to dstWAV.
func (a *AudioConverter) DecodeAT9ToWAV(ctx context.Context, srcPath, dstWAV string) error {
	if err := os.MkdirAll(filepath.Dir(dstWAV), 0o755); err != nil {
		return fmt.Errorf("create output dir for WAV: %w", err)
	}

	if strings.EqualFold(filepath.Ext(srcPath), ".wav") {
		return copyFile(srcPath, dstWAV)
	}

	var cmd *exec.Cmd
	switch {
	case strings.TrimSpace(a.VgmstreamPath) != "":
		cmd = exec.CommandContext(ctx, a.VgmstreamPath, "-o", dstWAV, srcPath)
	case strings.TrimSpace(a.At9ToolPath) != "":
		cmd = exec.CommandContext(ctx, a.At9ToolPath, "-d", srcPath, dstWAV)
	default:
		return fmt.Errorf("no AT9 decoder available: install vgmstream-cli or at9tool and run 'vita2ctf check-tools'")
	}

	a.log().Debug("decoding AT9 to WAV", "tool", cmd.Path, "src", srcPath, "dst", dstWAV)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("decode AT9 %q with %s failed: %w\n%s", srcPath, filepath.Base(cmd.Path), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EncodeWAVToVAG encodes a PCM .wav file into a PSP .vag sound file using wav2vag or rcomage vagenc.
func (a *AudioConverter) EncodeWAVToVAG(ctx context.Context, srcWAV, dstVAG string) error {
	if !a.CanEncodeVAG() {
		return fmt.Errorf("no VAG encoder available: run './install-tools.ps1' to install RCOMage (vagenc) or install wav2vag")
	}
	if err := os.MkdirAll(filepath.Dir(dstVAG), 0o755); err != nil {
		return fmt.Errorf("create output dir for VAG: %w", err)
	}

	var cmd *exec.Cmd
	if strings.TrimSpace(a.Wav2VagPath) != "" {
		cmd = exec.CommandContext(ctx, a.Wav2VagPath, srcWAV, dstVAG)
	} else {
		cmd = exec.CommandContext(ctx, a.RCOmagePath, "vagenc", srcWAV, dstVAG)
		cmd.Dir = filepath.Dir(a.RCOmagePath)
	}

	a.log().Debug("encoding WAV to VAG", "tool", cmd.Path, "src", srcWAV, "dst", dstVAG)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("encode VAG %q with %s failed: %w\n%s", srcWAV, filepath.Base(cmd.Path), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ConvertSFX converts a Vita sound effect (.at9 or .wav) to a PSP .vag file.
func (a *AudioConverter) ConvertSFX(ctx context.Context, srcPath, dstVAG, tempDir string) error {
	base := strings.TrimSuffix(filepath.Base(dstVAG), filepath.Ext(dstVAG))
	tmpWAV := filepath.Join(tempDir, base+".wav")
	if err := a.DecodeAT9ToWAV(ctx, srcPath, tmpWAV); err != nil {
		return err
	}
	return a.EncodeWAVToVAG(ctx, tmpWAV, dstVAG)
}

// ConvertBGMToBoot decodes a Vita BGM file, trims a short clip with a smooth fade-out,
// and encodes it as a PSP coldboot .vag sound.
func (a *AudioConverter) ConvertBGMToBoot(ctx context.Context, bgmPath, dstVAG, tempDir string, clipDuration time.Duration) error {
	if clipDuration <= 0 {
		clipDuration = DefaultBootClipDuration
	}
	rawWAV := filepath.Join(tempDir, "bgm_full.wav")
	trimmedWAV := filepath.Join(tempDir, "snd_boot_trimmed.wav")

	if err := a.DecodeAT9ToWAV(ctx, bgmPath, rawWAV); err != nil {
		return err
	}
	if err := TrimWAV(rawWAV, trimmedWAV, clipDuration, DefaultBootFadeOut); err != nil {
		return fmt.Errorf("trim BGM WAV for coldboot: %w", err)
	}
	return a.EncodeWAVToVAG(ctx, trimmedWAV, dstVAG)
}

// TrimWAV truncates an uncompressed PCM RIFF/WAVE file to maxDuration and applies
// a linear fade-out over fadeOut on 16-bit PCM streams.
func TrimWAV(srcWAV, dstWAV string, maxDuration, fadeOut time.Duration) error {
	raw, err := os.ReadFile(srcWAV)
	if err != nil {
		return fmt.Errorf("read WAV %q: %w", srcWAV, err)
	}
	if len(raw) < 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return fmt.Errorf("unsupported WAV header in %q", srcWAV)
	}

	var (
		audioFormat   uint16
		numChannels   uint16
		sampleRate    uint32
		bitsPerSample uint16
		blockAlign    uint16
		foundFmt      bool
		pcmData       []byte
	)

	// Walk RIFF chunks starting at offset 12.
	offset := 12
	for offset+8 <= len(raw) {
		chunkID := string(raw[offset : offset+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		dataStart := offset + 8
		dataEnd := dataStart + chunkSize
		if dataEnd > len(raw) {
			dataEnd = len(raw)
		}

		switch chunkID {
		case "fmt ":
			if dataEnd-dataStart < 16 {
				return fmt.Errorf("malformed fmt chunk in %q", srcWAV)
			}
			audioFormat = binary.LittleEndian.Uint16(raw[dataStart : dataStart+2])
			numChannels = binary.LittleEndian.Uint16(raw[dataStart+2 : dataStart+4])
			sampleRate = binary.LittleEndian.Uint32(raw[dataStart+4 : dataStart+8])
			blockAlign = binary.LittleEndian.Uint16(raw[dataStart+12 : dataStart+14])
			bitsPerSample = binary.LittleEndian.Uint16(raw[dataStart+14 : dataStart+16])
			foundFmt = true
		case "data":
			pcmData = raw[dataStart:dataEnd]
		}

		offset = dataEnd
		if chunkSize%2 == 1 {
			offset++ // RIFF chunks are word-aligned
		}
	}

	if !foundFmt || pcmData == nil {
		return fmt.Errorf("WAV %q missing fmt or data chunk", srcWAV)
	}
	if audioFormat != 1 {
		return fmt.Errorf("WAV %q uses non-PCM audio format %d (expected 1)", srcWAV, audioFormat)
	}
	if blockAlign == 0 || sampleRate == 0 {
		return fmt.Errorf("WAV %q has invalid sample rate or block alignment", srcWAV)
	}

	maxFrames := int(float64(sampleRate) * maxDuration.Seconds())
	totalFrames := len(pcmData) / int(blockAlign)
	keepFrames := totalFrames
	if maxFrames > 0 && maxFrames < keepFrames {
		keepFrames = maxFrames
	}

	trimmed := make([]byte, keepFrames*int(blockAlign))
	copy(trimmed, pcmData[:len(trimmed)])

	// Apply gentle linear fade-out for 16-bit PCM.
	if bitsPerSample == 16 && fadeOut > 0 && keepFrames > 0 {
		fadeFrames := int(float64(sampleRate) * fadeOut.Seconds())
		if fadeFrames > keepFrames {
			fadeFrames = keepFrames
		}
		startFade := keepFrames - fadeFrames
		for f := startFade; f < keepFrames; f++ {
			gain := float64(keepFrames-1-f) / float64(fadeFrames)
			for ch := 0; ch < int(numChannels); ch++ {
				idx := f*int(blockAlign) + ch*2
				sample := int16(binary.LittleEndian.Uint16(trimmed[idx : idx+2]))
				scaled := int16(float64(sample) * gain)
				binary.LittleEndian.PutUint16(trimmed[idx:idx+2], uint16(scaled))
			}
		}
	}

	// Build canonical 44-byte RIFF/WAVE header + trimmed PCM payload.
	var out bytes.Buffer
	byteRate := sampleRate * uint32(blockAlign)
	dataSize := uint32(len(trimmed))
	riffSize := 36 + dataSize

	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, riffSize)
	out.WriteString("WAVE")
	out.WriteString("fmt ")
	_ = binary.Write(&out, binary.LittleEndian, uint32(16))
	_ = binary.Write(&out, binary.LittleEndian, audioFormat)
	_ = binary.Write(&out, binary.LittleEndian, numChannels)
	_ = binary.Write(&out, binary.LittleEndian, sampleRate)
	_ = binary.Write(&out, binary.LittleEndian, byteRate)
	_ = binary.Write(&out, binary.LittleEndian, blockAlign)
	_ = binary.Write(&out, binary.LittleEndian, bitsPerSample)
	out.WriteString("data")
	_ = binary.Write(&out, binary.LittleEndian, dataSize)
	out.Write(trimmed)

	if err := os.MkdirAll(filepath.Dir(dstWAV), 0o755); err != nil {
		return fmt.Errorf("create dir for trimmed WAV: %w", err)
	}
	if err := os.WriteFile(dstWAV, out.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write trimmed WAV %q: %w", dstWAV, err)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %q: %w", src, err)
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("create %q: %w", dst, err)
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("copy %q to %q: %w", src, dst, err)
	}
	return nil
}
