package media

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestPCM16WAV(t *testing.T, path string, sampleRate uint32, seconds int) {
	t.Helper()
	numChannels := uint16(1)
	bitsPerSample := uint16(16)
	blockAlign := numChannels * (bitsPerSample / 8)
	totalFrames := int(sampleRate) * seconds
	pcm := make([]byte, totalFrames*int(blockAlign))
	for i := 0; i < totalFrames; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], uint16(int16(10000)))
	}

	var buf bytes.Buffer
	dataSize := uint32(len(pcm))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, numChannels)
	_ = binary.Write(&buf, binary.LittleEndian, sampleRate)
	_ = binary.Write(&buf, binary.LittleEndian, sampleRate*uint32(blockAlign))
	_ = binary.Write(&buf, binary.LittleEndian, blockAlign)
	_ = binary.Write(&buf, binary.LittleEndian, bitsPerSample)
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	buf.Write(pcm)

	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTrimWAVTruncatesAndFadesOut(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bgm.wav")
	dst := filepath.Join(dir, "boot.wav")

	// Write a 10-second 44100Hz mono PCM16 WAV.
	writeTestPCM16WAV(t, src, 44100, 10)

	if err := TrimWAV(src, dst, 2*time.Second, 500*time.Millisecond); err != nil {
		t.Fatalf("TrimWAV() error: %v", err)
	}

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		t.Fatalf("invalid output WAV header")
	}

	dataSize := binary.LittleEndian.Uint32(raw[40:44])
	wantSize := uint32(44100 * 2 * 2) // 2s * 44100Hz * 2 bytes
	if dataSize != wantSize {
		t.Errorf("trimmed WAV data size = %d, want %d", dataSize, wantSize)
	}

	// First sample should remain untouched (~10000).
	firstSample := int16(binary.LittleEndian.Uint16(raw[44:46]))
	if firstSample != 10000 {
		t.Errorf("first sample = %d, want 10000", firstSample)
	}
	// Last sample should fade to 0.
	lastSample := int16(binary.LittleEndian.Uint16(raw[len(raw)-2:]))
	if lastSample != 0 {
		t.Errorf("last sample = %d, want 0 after fade-out", lastSample)
	}
}
