package sff

import (
	"errors"
	"fmt"
	"io"
)

// This file holds the rules by which a v1 sheet says which bytes a sprite
// draws and with which palette, as Ikemen GO's loadSff reads them
// (src/image.go: loadSff, Sprite.readHeader, Sprite.read, shareCopy). The
// rules were checked against the real program, see
// .vibe/decisions/028-v1-reader-follows-ikemen-go-image-go.md:
//
//   - a sprite of length 0 draws the sprite its stored link names, pixels
//     and palette, when the link is an earlier sprite; otherwise it draws
//     nothing;
//   - a sprite with bytes of its own draws them, whatever its link says;
//   - a sprite that shares its palette takes the palette of the last sprite
//     with bytes before it; the first sprite with bytes and sprite (0,0) are
//     read apart: their palette is the last 768 bytes of their span;
//   - any other sprite has its palette block after the 0x0C marker that is
//     looked for backwards from the end of the sprite, and its pixel stream
//     stops there.

const (
	// v1PaletteMarker is the byte before an embedded palette block.
	v1PaletteMarker = 0x0C
	// v1ScanChunk is how many bytes are read at a time when the marker is looked for.
	v1ScanChunk = 4096
)

// v1Prev returns the last sprite before i that has bytes, -1 when none.
func v1Prev(table *V1SpriteTable, i int) int {
	for j := i - 1; j >= 0; j-- {
		if table.Sprites[j].Length > 0 {
			return j
		}
	}
	return -1
}

// v1PixelOwner returns the index of the sprite whose bytes sprite i draws.
// When pixelOwners is non-nil, pixelOwners[j] >= 0 is the already-known owner
// of sprite j (Load uses this to stay linear).
func v1PixelOwner(table *V1SpriteTable, i int, pixelOwners []int) (int, error) {
	for {
		if pixelOwners != nil && pixelOwners[i] >= 0 {
			return pixelOwners[i], nil
		}
		e := table.Sprites[i]
		if e.Length > 0 {
			return i, nil
		}
		if e.LinkedIndex < 0 || e.LinkedIndex >= i {
			return 0, fmt.Errorf("sprite %d has no pixel data and links to sprite %d, which is not an earlier sprite", i, e.LinkedIndex)
		}
		i = e.LinkedIndex
	}
}

// v1PaletteSource returns the index of the sprite whose own palette block
// sprite i draws with, -1 when there is none (a zero-length sprite with no
// earlier link).
func v1PaletteSource(table *V1SpriteTable, i int) int {
	for {
		e := table.Sprites[i]
		if e.Length == 0 {
			if e.LinkedIndex < 0 || e.LinkedIndex >= i {
				return -1
			}
			i = e.LinkedIndex
			continue
		}
		prev := v1Prev(table, i)
		if e.SharedPalette && prev >= 0 {
			i = prev
			continue
		}
		return i
	}
}

// v1FirstWithBytes is the first sprite that has bytes, -1 when none: the
// palette an external palette file replaces is the one it owns.
func v1FirstWithBytes(table *V1SpriteTable) int {
	for i, e := range table.Sprites {
		if e.Length > 0 {
			return i
		}
	}
	return -1
}

// v1Block returns where sprite i's pixel stream ends (a file offset) and
// where its own palette block is (a file offset; -1 for a sprite that shares
// the palette of another). i must be a sprite with bytes.
func v1Block(table *V1SpriteTable, r io.ReaderAt, i int) (streamEnd, palette int64, err error) {
	e := table.Sprites[i]
	prev := v1Prev(table, i)
	first := prev < 0 || e.Group == 0 && e.Image == 0
	same := e.SharedPalette && prev >= 0
	if first {
		size := int64(e.Length)
		if e.Next > e.Offset {
			size = e.Next - e.Offset
		}
		end := e.Offset + size
		if same {
			return end, -1, nil
		}
		return end, end - V1PaletteBlockSize, nil
	}
	blockEnd := e.Offset + int64(e.Length)
	if e.Next > e.Offset {
		blockEnd = e.Next
	}
	if same {
		return blockEnd, -1, nil
	}
	start := e.Offset + pcxHeaderSize
	pos, err := v1ScanForMarker(r, start, blockEnd-V1PaletteBlockSize-1)
	if err != nil {
		return 0, 0, err
	}
	if pos < 0 {
		pos = blockEnd - V1PaletteBlockSize - 1
	}
	return max(pos, start), pos + 1, nil
}

// v1ScanForMarker looks for the 0x0C marker backwards from from down to lowest and returns its offset, -1 when none.
func v1ScanForMarker(r io.ReaderAt, lowest, from int64) (int64, error) {
	buf := make([]byte, v1ScanChunk)
	for from >= lowest {
		start := max(lowest, from-v1ScanChunk+1)
		chunk := buf[:from-start+1]
		if err := readFullAt(r, chunk, start); err != nil {
			return 0, fmt.Errorf("looking for the palette marker: %w", err)
		}
		for k := len(chunk) - 1; k >= 0; k-- {
			if chunk[k] == v1PaletteMarker {
				return start + int64(k), nil
			}
		}
		from = start - 1
	}
	return -1, nil
}

// v1ImageData returns the length of the PCX data sprite i (a sprite with
// bytes) decodes, from its subheader to the end of its pixel stream, and the
// start of that data: its header, or all of it when shorter. The rest is not
// read, only checked to be in the file.
//
// A 3-plane PCX carries no palette block, its stream fills the whole
// declared Length (.vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md).
func v1ImageData(table *V1SpriteTable, r io.ReaderAt, i int) (length int, header []byte, err error) {
	e := table.Sprites[i]
	if err := checkDataLength("v1 sprite", e.Length); err != nil {
		return 0, nil, err
	}
	header = make([]byte, min(e.Length, pcxHeaderSize))
	if err := readFullAt(r, header, e.Offset); err != nil {
		return 0, nil, fmt.Errorf("reading pixel data: %w", err)
	}
	if isPCX3Plane(header) {
		return e.Length, header, v1CheckInFile(r, e.Offset+int64(e.Length)-1)
	}
	streamEnd, _, err := v1Block(table, r, i)
	if err != nil {
		return 0, nil, err
	}
	length = int(streamEnd - e.Offset)
	if length < 0 {
		return 0, nil, fmt.Errorf("sprite %d: its pixel stream ends before it starts", i)
	}
	if err := checkDataLength("v1 sprite", length); err != nil {
		return 0, nil, err
	}
	err = v1CheckInFile(r, e.Offset+int64(length)-1)
	// The Length of a SharedPalette sprite can overstate what is left in the
	// file by exactly a palette block, seen on the last sprite of real files
	// (.vibe/decisions/017-v1-last-shared-palette-sprite-trailing-block.md).
	if errors.Is(err, io.EOF) && e.SharedPalette && length > V1PaletteBlockSize {
		length -= V1PaletteBlockSize
		err = v1CheckInFile(r, e.Offset+int64(length)-1)
	}
	if err != nil {
		return 0, nil, err
	}
	return length, header[:min(length, len(header))], nil
}

func v1CheckInFile(r io.ReaderAt, offset int64) error {
	err := readFullAt(r, make([]byte, 1), offset)
	if err != nil {
		return fmt.Errorf("reading pixel data: %w", err)
	}
	return nil
}
