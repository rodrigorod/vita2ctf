package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
)

const (
	gimFormatRGBA8888 = 3
	gimOrderNormal    = 0
	gimOrderFaster    = 1 // PSP hardware 16-byte x 8-row swizzled tiles
)

// EncodeGIM encodes an image into a PSP little-endian 32-bit RGBA8888 .gim texture
// using PSP hardware tile swizzling (pixel_order = faster, matching GimConv defaults).
func EncodeGIM(src image.Image) ([]byte, error) {
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 || w > 512 || h > 512 {
		return nil, fmt.Errorf("invalid PSP GIM dimensions %dx%d (must be 1..512)", w, h)
	}

	// Convert source to non-premultiplied RGBA so R,G,B,A bytes match PNG directly.
	nrgba, ok := src.(*image.NRGBA)
	if !ok {
		nrgba = ResizeNRGBA(src, w, h)
	}

	// PSP 32-bit tile dimensions: 16 bytes (4 pixels) wide x 8 rows tall.
	const (
		tileW = 4
		tileH = 8
	)
	overW := alignUp(w, tileW)
	overH := alignUp(h, tileH)

	pixelBytes := make([]byte, overW*overH*4)
	dstIdx := 0
	for tileY := 0; tileY < overH; tileY += tileH {
		for tileX := 0; tileX < overW; tileX += tileW {
			for row := 0; row < tileH; row++ {
				sy := tileY + row
				for col := 0; col < tileW; col++ {
					sx := tileX + col
					if sx < w && sy < h {
						c := nrgba.NRGBAAt(b.Min.X+sx, b.Min.Y+sy)
						pixelBytes[dstIdx] = c.R
						pixelBytes[dstIdx+1] = c.G
						pixelBytes[dstIdx+2] = c.B
						pixelBytes[dstIdx+3] = c.A
					}
					dstIdx += 4
				}
			}
		}
	}

	// Build Image block payload (0x40-byte header + index table + pixel payload).
	imgDataSize := 0x40 + len(pixelBytes)
	imgBlockSize := uint32(0x10 + imgDataSize)
	picBlockSize := uint32(0x10) + imgBlockSize
	rootBlockSize := uint32(0x10) + picBlockSize

	var buf bytes.Buffer
	buf.Grow(int(0x10 + rootBlockSize))

	// Global 16-byte PSP little-endian GIM header ("MIG.00.1PSP\0\0\0\0\0").
	buf.WriteString("MIG.00.1PSP\x00\x00\x00\x00\x00")

	// Block 0x02: Root
	writeGIMBlockHeader(&buf, 0x0002, rootBlockSize, 0x10, 0x10)
	// Block 0x03: Picture
	writeGIMBlockHeader(&buf, 0x0003, picBlockSize, 0x10, 0x10)
	// Block 0x04: Image
	writeGIMBlockHeader(&buf, 0x0004, imgBlockSize, imgBlockSize, 0x10)

	// Image block structure (0x30 bytes).
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x30))              // structure_size
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))                 // unused
	_ = binary.Write(&buf, binary.LittleEndian, uint16(gimFormatRGBA8888)) // format = RGBA8888
	_ = binary.Write(&buf, binary.LittleEndian, uint16(gimOrderFaster))    // pixel_order = faster (swizzled)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(w))                 // width
	_ = binary.Write(&buf, binary.LittleEndian, uint16(h))                 // height
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))                // bpp
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x10))              // pitch_align
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x08))              // height_align
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))                 // dimension_count / unknown_12
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                 // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x30))              // next_index_block
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x40))              // frame_data_start
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x40+len(pixelBytes)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // plane_mask
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // level_type
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // level_count
	_ = binary.Write(&buf, binary.LittleEndian, uint16(3)) // frame_type
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // frame_count

	// Frame offset table at 0x30..0x3F (16 bytes aligned).
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0x40))
	buf.Write(make([]byte, 12))

	// Swizzled pixel data starting at 0x40.
	buf.Write(pixelBytes)

	return buf.Bytes(), nil
}

// ConvertPNGToGIM converts an image file on disk into a native PSP RGBA8888 .gim texture file.
func ConvertPNGToGIM(srcPath, dstGIMPath string) error {
	img, err := LoadImage(srcPath)
	if err != nil {
		return err
	}
	gimBytes, err := EncodeGIM(img)
	if err != nil {
		return fmt.Errorf("encode GIM for %q: %w", srcPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(dstGIMPath), 0o755); err != nil {
		return fmt.Errorf("create dir for %q: %w", dstGIMPath, err)
	}
	if err := os.WriteFile(dstGIMPath, gimBytes, 0o644); err != nil {
		return fmt.Errorf("write GIM %q: %w", dstGIMPath, err)
	}
	return nil
}

// DecodeGIM decodes a PSP little-endian RGBA8888 .gim texture back to *image.NRGBA (for verification & tests).
func DecodeGIM(data []byte) (*image.NRGBA, error) {
	if len(data) < 0x80 || string(data[0:12]) != "MIG.00.1PSP\x00" {
		return nil, fmt.Errorf("invalid PSP GIM header")
	}

	pos := 0x10
	for pos+0x10 <= len(data) {
		blockType := binary.LittleEndian.Uint16(data[pos : pos+2])
		nextBlock := int(binary.LittleEndian.Uint32(data[pos+8 : pos+12]))
		dataOffset := int(binary.LittleEndian.Uint32(data[pos+12 : pos+16]))
		contentStart := pos + dataOffset

		if blockType == 0x0004 {
			if contentStart+0x40 > len(data) {
				return nil, fmt.Errorf("truncated GIM image block")
			}
			format := binary.LittleEndian.Uint16(data[contentStart+4 : contentStart+6])
			pixelOrder := binary.LittleEndian.Uint16(data[contentStart+6 : contentStart+8])
			w := int(binary.LittleEndian.Uint16(data[contentStart+8 : contentStart+10]))
			h := int(binary.LittleEndian.Uint16(data[contentStart+10 : contentStart+12]))
			frameStart := int(binary.LittleEndian.Uint32(data[contentStart+28 : contentStart+32]))
			frameEnd := int(binary.LittleEndian.Uint32(data[contentStart+32 : contentStart+36]))

			if format != gimFormatRGBA8888 {
				return nil, fmt.Errorf("unsupported GIM pixel format %d", format)
			}
			pixStart := contentStart + frameStart
			pixEnd := contentStart + frameEnd
			if pixEnd > len(data) || pixStart >= pixEnd {
				return nil, fmt.Errorf("invalid GIM pixel range [%d:%d]", pixStart, pixEnd)
			}
			pix := data[pixStart:pixEnd]
			out := image.NewNRGBA(image.Rect(0, 0, w, h))

			if pixelOrder == gimOrderNormal {
				idx := 0
				for y := 0; y < h; y++ {
					for x := 0; x < w; x++ {
						out.SetNRGBA(x, y, color.NRGBA{R: pix[idx], G: pix[idx+1], B: pix[idx+2], A: pix[idx+3]})
						idx += 4
					}
				}
				return out, nil
			}

			const tileW, tileH = 4, 8
			overW := alignUp(w, tileW)
			overH := alignUp(h, tileH)
			idx := 0
			for tileY := 0; tileY < overH; tileY += tileH {
				for tileX := 0; tileX < overW; tileX += tileW {
					for row := 0; row < tileH; row++ {
						sy := tileY + row
						for col := 0; col < tileW; col++ {
							sx := tileX + col
							if sx < w && sy < h && idx+4 <= len(pix) {
								out.SetNRGBA(sx, sy, color.NRGBA{R: pix[idx], G: pix[idx+1], B: pix[idx+2], A: pix[idx+3]})
							}
							idx += 4
						}
					}
				}
			}
			return out, nil
		}

		if nextBlock <= 0 {
			break
		}
		pos += nextBlock
	}
	return nil, fmt.Errorf("GIM contains no image block (0x04)")
}

func writeGIMBlockHeader(buf *bytes.Buffer, blockType uint16, blockSize, nextBlock, dataOffset uint32) {
	_ = binary.Write(buf, binary.LittleEndian, blockType)
	_ = binary.Write(buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(buf, binary.LittleEndian, blockSize)
	_ = binary.Write(buf, binary.LittleEndian, nextBlock)
	_ = binary.Write(buf, binary.LittleEndian, dataOffset)
}

func alignUp(v, align int) int {
	if v%align == 0 {
		return v
	}
	return v + (align - v%align)
}
