package builder

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
)

const (
	rcoSignature   uint32 = 0x46525000 // "\x00PRF"
	rcoNullPtr     uint32 = 0xFFFFFFFF
	rcoHeaderSize         = 0xA4 // sizeof(PRFHeader)
	rcoComprNone          = 0
	rcoComprZlib          = 1
	rcoComprRLZ           = 2
	rcoTableImg           = 4
	rcoTableModel         = 5
	rcoTableSound         = 6
)

// lzrDecompress implements Sony PSP LZR / RLZ decompression (based on BenHur's libLZR 0.11).
func lzrDecompress(in []byte, outCapacity int) ([]byte, error) {
	if len(in) < 5 {
		return nil, fmt.Errorf("LZR input too short (%d bytes)", len(in))
	}
	if outCapacity < 0 {
		return nil, fmt.Errorf("invalid LZR output capacity %d", outCapacity)
	}

	streamType := int8(in[0])
	buffer := binary.BigEndian.Uint32(in[1:5])
	inPos := 5

	if streamType < 0 {
		// Uncompressed raw copy mode.
		copyLen := int(buffer)
		if copyLen > outCapacity || inPos+copyLen > len(in) {
			return nil, fmt.Errorf("LZR raw copy out of bounds (len=%d, cap=%d, avail=%d)", copyLen, outCapacity, len(in)-inPos)
		}
		out := make([]byte, copyLen)
		copy(out, in[inPos:inPos+copyLen])
		return out, nil
	}

	out := make([]byte, outCapacity)
	outPos := 0

	var buf [2800]byte
	for i := range buf {
		buf[i] = 0x80
	}

	mask := uint32(0xFFFFFFFF)
	var lastChar byte
	bufOff := 0

	readByte := func() byte {
		if inPos < len(in) {
			b := in[inPos]
			inPos++
			return b
		}
		return 0
	}

	fillBuffer := func(testMask *uint32) {
		if *testMask <= 0x00FFFFFF {
			buffer = (buffer << 8) + uint32(readByte())
			mask = (*testMask) << 8
		}
	}

	nextBit := func(probIdx int, number *int, testMask *uint32) int {
		fillBuffer(testMask)
		value := (mask >> 8) * uint32(buf[probIdx])
		if testMask != &mask {
			*testMask = value
		}
		buf[probIdx] -= buf[probIdx] >> 3
		if number != nil {
			*number <<= 1
		}
		if buffer < value {
			mask = value
			buf[probIdx] += 31
			if number != nil {
				*number++
			}
			return 1
		}
		buffer -= value
		mask -= value
		return 0
	}

	getNumber := func(nBits int, baseIdx int, inc int) (int, int) {
		number := 1
		if nBits >= 3 {
			nextBit(baseIdx+3*inc, &number, &mask)
			if nBits >= 4 {
				nextBit(baseIdx+3*inc, &number, &mask)
				if nBits >= 5 {
					fillBuffer(&mask)
					for ; nBits >= 5; nBits-- {
						number <<= 1
						mask >>= 1
						if buffer < mask {
							number++
						} else {
							buffer -= mask
						}
					}
				}
			}
		}
		flag := nextBit(baseIdx, &number, &mask)
		if nBits >= 1 {
			nextBit(baseIdx+inc, &number, &mask)
			if nBits >= 2 {
				nextBit(baseIdx+2*inc, &number, &mask)
			}
		}
		return number, flag
	}

	for {
		ptr1 := bufOff + 2488
		if nextBit(ptr1, nil, &mask) == 0 {
			// Single new byte.
			if bufOff > 0 {
				bufOff--
			}
			if outPos >= outCapacity {
				return nil, fmt.Errorf("LZR output overflow at %d", outPos)
			}
			ctxBase := (((((outPos & 0x07) << 8) + int(lastChar)) >> uint(streamType)) & 0x07)*0xFF - 1
			j := 1
			for j <= 0xFF {
				nextBit(ctxBase+j, &j, &mask)
			}
			out[outPos] = byte(j)
			outPos++
		} else {
			// Back-referenced sequence.
			testMask := mask
			nBits := -1
			var flag int
			for {
				ptr1 += 8
				flag = nextBit(ptr1, nil, &testMask)
				nBits += flag
				if flag == 0 || nBits >= 6 {
					break
				}
			}

			ptr2 := nBits + 2033
			j := 64
			var seqLen int
			if flag != 0 || nBits >= 0 {
				lenBase := (nBits << 5) + (((outPos << uint(nBits)) & 0x03) << 3) + bufOff + 2552
				seqLen, flag = getNumber(nBits, lenBase, 8)
				if seqLen == 0xFF {
					return out[:outPos], nil
				}
				if flag != 0 || nBits > 0 {
					ptr2 += 56
					j = 352
				}
			} else {
				seqLen = 1
			}

			i := 1
			for {
				nBits = (i << 4) - j
				flag = nextBit(ptr2+(i<<3), &i, &mask)
				if nBits >= 0 {
					break
				}
			}

			var seqOff int
			if flag != 0 || nBits > 0 {
				if flag == 0 {
					nBits -= 8
				}
				seqOff, flag = getNumber(nBits/8, nBits+2344, 1)
			} else {
				seqOff = 1
			}

			srcIdx := outPos - seqOff
			if srcIdx < 0 {
				return nil, fmt.Errorf("LZR invalid back-reference offset %d at pos %d", seqOff, outPos)
			}
			endPos := outPos + seqLen + 1
			if endPos > outCapacity {
				return nil, fmt.Errorf("LZR sequence overflow (%d > %d)", endPos, outCapacity)
			}
			bufOff = ((endPos + 1) & 0x01) + 0x06
			for outPos < endPos {
				out[outPos] = out[srcIdx]
				outPos++
				srcIdx++
			}
		}
		lastChar = out[outPos-1]
	}
}

func zlibCompressData(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	zw, err := zlib.NewWriterLevel(&b, zlib.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func align4(n uint32) uint32 {
	if rem := n % 4; rem != 0 {
		return n + (4 - rem)
	}
	return n
}

// IsRLZRCO reports whether the given .rco file uses RLZ compression in its header or image/model entries.
func IsRLZRCO(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if len(raw) < rcoHeaderSize || binary.LittleEndian.Uint32(raw[0:4]) != rcoSignature {
		return false, nil
	}
	hdrComp := binary.LittleEndian.Uint32(raw[0x0C:0x10]) >> 4
	return hdrComp == rcoComprRLZ, nil
}

// ConvertRLZRCOToZlib transcodes a Sony PSP RLZ-compressed .rco file into a standard ZLIB-compressed
// .rco file that RCOmage can dump and recompile natively without Resurssiklunssi.
// If the input .rco does not use RLZ compression, it is copied unchanged to dstPath.
func ConvertRLZRCOToZlib(srcPath, dstPath string) (bool, error) {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return false, fmt.Errorf("read RCO %q: %w", srcPath, err)
	}
	if len(raw) < rcoHeaderSize {
		return false, fmt.Errorf("file %q too small to be an RCO", srcPath)
	}
	if binary.LittleEndian.Uint32(raw[0:4]) != rcoSignature {
		return false, copyFile(srcPath, dstPath)
	}

	compField := binary.LittleEndian.Uint32(raw[0x0C:0x10])
	hdrComp := compField >> 4
	umdFlag := compField & 0x0F

	if hdrComp != rcoComprRLZ {
		// Check if uncompressed/zlib RCO still has RLZ-compressed image/model entries?
		// Standard PSP 6.60/6.61 flash0 RCOs use hdrComp == 2 (RLZ) for header + text + images.
		return false, copyFile(srcPath, dstPath)
	}

	// Copy 164-byte PRFHeader for in-place updates.
	hdr := make([]byte, rcoHeaderSize)
	copy(hdr, raw[:rcoHeaderSize])
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(hdr[off : off+4]) }
	putU32 := func(off int, val uint32) { binary.LittleEndian.PutUint32(hdr[off:off+4], val) }

	// 1. Decompress RLZ header tables starting at 0xA4.
	if len(raw) < rcoHeaderSize+12 {
		return false, fmt.Errorf("truncated HeaderComprInfo in %q", srcPath)
	}
	lenPacked := binary.LittleEndian.Uint32(raw[rcoHeaderSize : rcoHeaderSize+4])
	lenUnpacked := binary.LittleEndian.Uint32(raw[rcoHeaderSize+4 : rcoHeaderSize+8])
	lenLongestText := binary.LittleEndian.Uint32(raw[rcoHeaderSize+8 : rcoHeaderSize+12])

	packedStart := rcoHeaderSize + 12
	packedEnd := packedStart + int(lenPacked)
	if packedEnd > len(raw) {
		return false, fmt.Errorf("truncated RLZ header payload in %q", srcPath)
	}

	tables, err := lzrDecompress(raw[packedStart:packedEnd], int(lenUnpacked))
	if err != nil {
		return false, fmt.Errorf("decompress RLZ header tables in %q: %w", srcPath, err)
	}
	if len(tables) != int(lenUnpacked) {
		// Pad or adjust if exact decoded size differs slightly.
		padded := make([]byte, lenUnpacked)
		copy(padded, tables)
		tables = padded
	}

	// 2. Transcode compressed TextData blocks (RLZ -> ZLIB) if present.
	oldPTextData := u32(0x38)
	oldLTextData := u32(0x3C)
	var newTextBuf bytes.Buffer
	if oldPTextData != rcoNullPtr && oldLTextData > 0 {
		pos := int(oldPTextData)
		for pos+16 <= len(raw) {
			lang := binary.LittleEndian.Uint16(raw[pos : pos+2])
			unk := binary.LittleEndian.Uint16(raw[pos+2 : pos+4])
			nextOff := binary.LittleEndian.Uint32(raw[pos+4 : pos+8])
			tPackedLen := binary.LittleEndian.Uint32(raw[pos+8 : pos+12])
			tUnpackedLen := binary.LittleEndian.Uint32(raw[pos+12 : pos+16])

			tStart := pos + 16
			tEnd := tStart + int(tPackedLen)
			if tEnd > len(raw) {
				return false, fmt.Errorf("truncated RLZ text block (lang=%d) in %q", lang, srcPath)
			}

			var zText []byte
			if tUnpackedLen == 0 {
				zText = nil
			} else {
				unpackedText, err := lzrDecompress(raw[tStart:tEnd], int(tUnpackedLen))
				if err != nil {
					return false, fmt.Errorf("decompress RLZ text (lang=%d) in %q: %w", lang, srcPath, err)
				}
				zText, err = zlibCompressData(unpackedText)
				if err != nil {
					return false, fmt.Errorf("zlib-compress text (lang=%d): %w", lang, err)
				}
			}

			paddedLen := align4(uint32(len(zText)))
			var newNext uint32
			if nextOff != 0 {
				newNext = 16 + paddedLen
			}

			_ = binary.Write(&newTextBuf, binary.LittleEndian, lang)
			_ = binary.Write(&newTextBuf, binary.LittleEndian, unk)
			_ = binary.Write(&newTextBuf, binary.LittleEndian, newNext)
			_ = binary.Write(&newTextBuf, binary.LittleEndian, uint32(len(zText)))
			_ = binary.Write(&newTextBuf, binary.LittleEndian, tUnpackedLen)
			newTextBuf.Write(zText)
			if pad := int(paddedLen) - len(zText); pad > 0 {
				newTextBuf.Write(make([]byte, pad))
			}

			if nextOff == 0 {
				break
			}
			pos += int(nextOff)
		}
	}

	// 3. Collect all RCOImgModelEntry (Image & Model) and RCOSoundEntry locations inside `tables`
	//    so we can transcode RLZ images/models to ZLIB and rebase absolute file offsets cleanly.
	type mediaRef struct {
		entryOff  int // offset of RCOImgModelEntry inside `tables`
		hasUnpack bool
		format    uint16
		comp      uint16
		sizePack  uint32
		offset    uint32
		sizeUnp   uint32
		payload   []byte
		newComp   uint16
	}
	type soundRef struct {
		entryOff int // offset of RCOSoundEntry inside `tables`
		channels uint16
		oldOff   uint32
		size     uint32
	}

	var imgRefs []*mediaRef
	var modelRefs []*mediaRef
	var soundRefs []*soundRef

	pMainTable := u32(0x10)
	if pMainTable != rcoNullPtr {
		var walkEntry func(virtOff uint32)
		walkEntry = func(virtOff uint32) {
			tOff := int(virtOff) - rcoHeaderSize
			if tOff < 0 || tOff+0x28 > len(tables) {
				return
			}
			typeID := binary.LittleEndian.Uint16(tables[tOff : tOff+2])
			eType := typeID & 0xFF
			eID := (typeID & 0xFF00) >> 8
			eHeadSize := binary.LittleEndian.Uint32(tables[tOff+8 : tOff+12])
			numSubs := binary.LittleEndian.Uint32(tables[tOff+16 : tOff+20])
			nextOff := binary.LittleEndian.Uint32(tables[tOff+20 : tOff+24])

			extraOff := tOff + 0x28
			if eType == 1 && (eID == rcoTableImg || eID == rcoTableModel) && extraOff+12 <= len(tables) {
				fmtVal := binary.LittleEndian.Uint16(tables[extraOff : extraOff+2])
				compVal := binary.LittleEndian.Uint16(tables[extraOff+2 : extraOff+4])
				compLow := compVal & 0xFF
				sizePack := binary.LittleEndian.Uint32(tables[extraOff+4 : extraOff+8])
				dataOff := binary.LittleEndian.Uint32(tables[extraOff+8 : extraOff+12])

				hasUnpack := true
				if compLow == rcoComprNone && (nextOff == 0 || nextOff < 0x28+16) {
					hasUnpack = false
				}
				sizeUnp := sizePack
				if hasUnpack && extraOff+16 <= len(tables) {
					sizeUnp = binary.LittleEndian.Uint32(tables[extraOff+12 : extraOff+16])
				}

				ref := &mediaRef{
					entryOff:  extraOff,
					hasUnpack: hasUnpack,
					format:    fmtVal,
					comp:      compVal,
					sizePack:  sizePack,
					offset:    dataOff,
					sizeUnp:   sizeUnp,
					newComp:   compVal,
				}
				if eID == rcoTableImg {
					imgRefs = append(imgRefs, ref)
				} else {
					modelRefs = append(modelRefs, ref)
				}
			} else if eType == 1 && eID == rcoTableSound && extraOff+12 <= len(tables) {
				channels := binary.LittleEndian.Uint16(tables[extraOff+2 : extraOff+4])
				sizeTotal := binary.LittleEndian.Uint32(tables[extraOff+4 : extraOff+8])
				dataOff := binary.LittleEndian.Uint32(tables[extraOff+8 : extraOff+12])
				soundRefs = append(soundRefs, &soundRef{
					entryOff: extraOff,
					channels: channels,
					oldOff:   dataOff,
					size:     sizeTotal,
				})
			}

			// Walk child entries.
			if numSubs > 0 {
				childVirt := virtOff + 0x28
				if eHeadSize > 0 && eHeadSize != 0x28 {
					childVirt = virtOff + eHeadSize
				}
				// Container tables (type==0 or main table) have children immediately after 0x28 header.
				if eType == 0 || eID == 1 {
					cur := childVirt
					for i := uint32(0); i < numSubs; i++ {
						cOff := int(cur) - rcoHeaderSize
						if cOff < 0 || cOff+0x28 > len(tables) {
							break
						}
						walkEntry(cur)
						cNext := binary.LittleEndian.Uint32(tables[cOff+20 : cOff+24])
						if cNext == 0 {
							break
						}
						cur += cNext
					}
				}
			}
		}
		walkEntry(pMainTable)
	}

	oldPImgData := u32(0x80)
	oldPSoundData := u32(0x88)
	oldLSoundData := u32(0x8C)
	oldPModelData := u32(0x90)

	// Transcode each RLZ image/model payload -> ZLIB (or copy raw if already NONE/ZLIB).
	// Note: RCOImgModelEntry.offset is relative to header.pImgData / header.pModelData!
	transcodeMediaRefs := func(refs []*mediaRef, sectionBase uint32) ([]byte, error) {
		if len(refs) == 0 {
			return nil, nil
		}
		if sectionBase == rcoNullPtr {
			return nil, fmt.Errorf("missing section base pointer for %d media entries", len(refs))
		}
		var sec bytes.Buffer
		for _, r := range refs {
			absStart := int(sectionBase) + int(r.offset)
			absEnd := absStart + int(r.sizePack)
			if absStart < 0 || absEnd > len(raw) {
				return nil, fmt.Errorf("RCO media entry out of bounds (base=0x%x, rel=0x%x, len=0x%x, fileSize=0x%x)", sectionBase, r.offset, r.sizePack, len(raw))
			}
			srcChunk := raw[absStart:absEnd]
			compLow := r.comp & 0xFF
			if compLow == rcoComprRLZ {
				unpacked, err := lzrDecompress(srcChunk, int(r.sizeUnp))
				if err != nil {
					return nil, fmt.Errorf("decompress RLZ image/model at 0x%x (rel 0x%x): %w", absStart, r.offset, err)
				}
				zData, err := zlibCompressData(unpacked)
				if err != nil {
					return nil, err
				}
				r.payload = zData
				r.newComp = (r.comp & 0xFF00) | rcoComprZlib
			} else {
				r.payload = srcChunk
				r.newComp = r.comp
			}
			newRelOff := uint32(sec.Len())
			sec.Write(r.payload)
			if rem := sec.Len() % 4; rem != 0 {
				sec.Write(make([]byte, 4-rem))
			}

			// Patch RCOImgModelEntry strictly in-place inside `tables` (relative offset!).
			binary.LittleEndian.PutUint16(tables[r.entryOff+2:r.entryOff+4], r.newComp)
			binary.LittleEndian.PutUint32(tables[r.entryOff+4:r.entryOff+8], uint32(len(r.payload)))
			binary.LittleEndian.PutUint32(tables[r.entryOff+8:r.entryOff+12], newRelOff)
			if r.hasUnpack {
				binary.LittleEndian.PutUint32(tables[r.entryOff+12:r.entryOff+16], r.sizeUnp)
			}
		}
		return sec.Bytes(), nil
	}

	newImgData, err := transcodeMediaRefs(imgRefs, oldPImgData)
	if err != nil {
		return false, fmt.Errorf("transcode ImageData in %q: %w", srcPath, err)
	}
	newModelData, err := transcodeMediaRefs(modelRefs, oldPModelData)
	if err != nil {
		return false, fmt.Errorf("transcode ModelData in %q: %w", srcPath, err)
	}

	// Copy original SoundData verbatim (RCOSoundEntry offsets are relative to header.pSoundData).
	_ = soundRefs
	var soundDataBytes []byte
	if oldPSoundData != rcoNullPtr && oldLSoundData > 0 && int(oldPSoundData)+int(oldLSoundData) <= len(raw) {
		soundDataBytes = raw[oldPSoundData : oldPSoundData+oldLSoundData]
	}

	// 4. Compress updated `tables` with ZLIB and compute final section file offsets in a single pass.
	finalZTables, err := zlibCompressData(tables)
	if err != nil {
		return false, fmt.Errorf("zlib-compress tables: %w", err)
	}

	cursor := uint32(rcoHeaderSize) + 12 + align4(uint32(len(finalZTables)))
	var newPTextData, newPImgData, newPSoundData, newPModelData uint32

	if newTextBuf.Len() > 0 {
		newPTextData = cursor
		cursor += align4(uint32(newTextBuf.Len()))
	} else {
		newPTextData = oldPTextData
	}

	if len(newImgData) > 0 {
		newPImgData = cursor
		cursor += align4(uint32(len(newImgData)))
	} else {
		newPImgData = rcoNullPtr
	}

	if len(soundDataBytes) > 0 {
		newPSoundData = cursor
		cursor += align4(uint32(len(soundDataBytes)))
	} else {
		newPSoundData = rcoNullPtr
	}

	if len(newModelData) > 0 {
		newPModelData = cursor
	} else {
		newPModelData = rcoNullPtr
	}

	// 5. Finalize PRFHeader and write complete ZLIB RCO file.
	putU32(0x0C, (rcoComprZlib<<4)|umdFlag)
	if newTextBuf.Len() > 0 {
		putU32(0x38, newPTextData)
		putU32(0x3C, uint32(newTextBuf.Len()))
	}
	if len(newImgData) > 0 {
		putU32(0x80, newPImgData)
		putU32(0x84, uint32(len(newImgData)))
	}
	if len(soundDataBytes) > 0 {
		putU32(0x88, newPSoundData)
		putU32(0x8C, uint32(len(soundDataBytes)))
	}
	if len(newModelData) > 0 {
		putU32(0x90, newPModelData)
		putU32(0x94, uint32(len(newModelData)))
	}

	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(finalZTables)))
	_ = binary.Write(&out, binary.LittleEndian, lenUnpacked)
	_ = binary.Write(&out, binary.LittleEndian, lenLongestText)
	out.Write(finalZTables)
	if pad := int(align4(uint32(len(finalZTables)))) - len(finalZTables); pad > 0 {
		out.Write(make([]byte, pad))
	}

	writeSection := func(sec []byte) {
		if len(sec) == 0 {
			return
		}
		out.Write(sec)
		if pad := int(align4(uint32(len(sec)))) - len(sec); pad > 0 {
			out.Write(make([]byte, pad))
		}
	}
	writeSection(newTextBuf.Bytes())
	writeSection(newImgData)
	writeSection(soundDataBytes)
	writeSection(newModelData)

	if err := os.WriteFile(dstPath, out.Bytes(), 0o644); err != nil {
		return false, fmt.Errorf("write transcoded ZLIB RCO %q: %w", dstPath, err)
	}
	return true, nil
}
