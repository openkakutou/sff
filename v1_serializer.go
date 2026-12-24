package sff

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
)

// V1WriteSprite describes one sprite to serialize into a .sff v1 file via
// SerializeV1: its (group, image) key, its axis (pivot) point, and either
// its own PCX-encoded pixel data or a link to another sprite already in the
// same call's Sprites slice.
//
// A sprite is written the way Ikemen GO reads it (see
// .vibe/decisions/028-v1-reader-follows-ikemen-go-image-go.md): without
// PixelData it is a zero-length sprite that draws the sprite LinkedIndex
// names, pixels and palette (a Palette on it is ignored, it has no bytes to
// hold one); with PixelData it draws them, whatever LinkedIndex says, and
// when SharedPalette is false they are followed by the 0x0C palette marker
// (written unless PixelData already ends with it, as EncodePCX's output does)
// and the 768-byte Palette.
//
// This is a write-only counterpart to V1SpriteEntry, not that same type
// reused: V1SpriteEntry carries Offset/Length, facts ParseV1 computes while
// reading a file, not values a caller should be trusted to supply when
// writing one — see
// .vibe/decisions/005-sff-v1-serialize-is-semantic-not-byte-exact-round-trip.md.
type V1WriteSprite struct {
	// Group is the sprite group index.
	Group int
	// Image is the sprite's image index within Group.
	Image int
	// AxisX is the horizontal offset from the sprite's top-left corner to
	// its axis (pivot) point.
	AxisX int
	// AxisY is the vertical offset from the sprite's top-left corner to
	// its axis (pivot) point.
	AxisY int
	// SharedPalette marks this sprite as reusing the previous sprite's
	// palette instead of carrying its own.
	SharedPalette bool
	// PixelData is this sprite's PCX-encoded pixel data, e.g. produced by
	// EncodePCX. Leave it nil/empty to write this sprite as a linked
	// sprite that reuses another sprite's pixel data instead — see
	// LinkedIndex.
	PixelData []byte
	// Palette is this sprite's own embedded 768-byte RGB palette block
	// (256 triplets, 3 bytes/color, matching DecodeV1Palette's input
	// shape). Required whenever SharedPalette is false: real .sff v1 files
	// always embed an owning sprite's palette immediately after its own
	// pixel data, folded into the subheader's declared Length rather than
	// following it — see
	// .vibe/decisions/012-v1-palette-block-lives-inside-declared-length.md.
	// Ignored when SharedPalette is true.
	Palette []byte
	// LinkedIndex is the index, within the Sprites slice passed to
	// SerializeV1, of the sprite this one shares pixel data with. Only
	// meaningful when PixelData is empty. SerializeV1 writes the link as is
	// when readers follow it, and otherwise writes a copy of the target's
	// pixels (LinkedIndex 0) so the file reads back the target's pixels.
	LinkedIndex int
}

// SerializeV1 writes a .sff v1 file to w: the fixed 512-byte header
// followed by one 32-byte subheader plus pixel data blob per sprite, in
// order, chained via each subheader's "next subfile" offset — the layout
// ParseV1 reads back.
//
// version is written verbatim as the file's four raw version bytes.
// sharedPalette sets the header's file-level palette-sharing flag
// (SPRPALTYPE_SHARED); it is independent of each V1WriteSprite's own
// SharedPalette field, which governs whether that individual sprite reuses
// the palette of the last sprite with bytes before it. The header's
// group/image counts are derived from sprites rather than taken from the
// caller, so they can never disagree with what is actually written:
// ImageCount is len(sprites), and GroupCount is the number of distinct Group
// values present.
//
// A sprite without PixelData reads back the pixels and the palette of its
// LinkedIndex target (followed recursively) when the target is an earlier
// sprite, which is how Ikemen GO follows a link; a link to a later sprite is
// written as a copy of the target's pixels and palette. SerializeV1 returns
// an error when a link is out of range, self-referencing or never reaches
// pixel data, when a group, image, axis or link does not fit the 16 bits the
// format gives it, or when the file would be larger than the 32 bits of its
// offsets address. The sprites slice is not modified.
//
// SerializeV1 always produces a fresh, valid layout — it does not attempt
// to reproduce any original file's exact byte layout or PCX encoding
// choices; see
// .vibe/decisions/005-sff-v1-serialize-is-semantic-not-byte-exact-round-trip.md.
func SerializeV1(w io.Writer, version [4]byte, sharedPalette bool, sprites []V1WriteSprite) error {
	for i, s := range sprites {
		if err := checkV1WriteSprite(i, s); err != nil {
			return err
		}
	}
	sprites, err := v1ReadableLinks(sprites)
	if err != nil {
		return err
	}

	groups := make(map[int]struct{}, len(sprites))
	for _, s := range sprites {
		groups[s.Group] = struct{}{}
	}

	offsets := make([]uint32, len(sprites))
	cur := int64(headerSize)
	for i, s := range sprites {
		if cur > math.MaxUint32 {
			return fmt.Errorf("sff: v1: the file is larger than the 4 GiB its 32-bit offsets address (sprite %d, group %d, image %d)", i, s.Group, s.Image)
		}
		offsets[i] = uint32(cur)
		cur += subheaderSize + int64(v1Length(s))
	}
	if cur > math.MaxUint32 {
		return fmt.Errorf("sff: v1: the file is %d bytes, larger than the 4 GiB its 32-bit offsets address", cur)
	}

	if err := writeV1Header(w, version, sharedPalette, len(groups), len(sprites), offsets); err != nil {
		return err
	}

	for i, s := range sprites {
		next := uint32(0)
		if i+1 < len(sprites) {
			next = offsets[i+1]
		}
		if err := writeV1Subheader(w, next, uint32(v1Length(s)), s); err != nil {
			return fmt.Errorf("sff: v1: writing sprite %d subheader: %w", i, err)
		}
		if len(s.PixelData) == 0 {
			continue
		}
		if _, err := w.Write(s.PixelData); err != nil {
			return fmt.Errorf("sff: v1: writing sprite %d pixel data: %w", i, err)
		}
		if s.SharedPalette {
			continue
		}
		if v1NeedsMarker(s) {
			if _, err := w.Write([]byte{v1PaletteMarker}); err != nil {
				return fmt.Errorf("sff: v1: writing sprite %d palette marker: %w", i, err)
			}
		}
		if _, err := w.Write(s.Palette); err != nil {
			return fmt.Errorf("sff: v1: writing sprite %d palette: %w", i, err)
		}
	}

	return nil
}

// checkV1WriteSprite refuses what the format cannot hold, naming the sprite.
func checkV1WriteSprite(i int, s V1WriteSprite) error {
	name := fmt.Sprintf("sprite %d (group %d, image %d)", i, s.Group, s.Image)
	if s.Group < 0 || s.Group > math.MaxUint16 || s.Image < 0 || s.Image > math.MaxUint16 {
		return fmt.Errorf("sff: v1: %s: group and image must be between 0 and %d", name, math.MaxUint16)
	}
	if s.AxisX < math.MinInt16 || s.AxisX > math.MaxInt16 || s.AxisY < math.MinInt16 || s.AxisY > math.MaxInt16 {
		return fmt.Errorf("sff: v1: %s: axis (%d, %d) does not fit 16 bits", name, s.AxisX, s.AxisY)
	}
	if len(s.PixelData) == 0 {
		if s.LinkedIndex < 0 || s.LinkedIndex > math.MaxUint16 {
			return fmt.Errorf("sff: v1: %s: link %d does not fit 16 bits", name, s.LinkedIndex)
		}
		return nil
	}
	if !s.SharedPalette && len(s.Palette) != V1PaletteBlockSize {
		return fmt.Errorf("sff: v1: %s does not share a palette and needs its own %d-byte Palette, got %d bytes", name, V1PaletteBlockSize, len(s.Palette))
	}
	return nil
}

// v1ReadableLinks returns a copy of sprites (input untouched, see the
// aliasing contract in v1_edit.go) in which every sprite without PixelData
// whose link a reader would not follow, a link to a later sprite, carries a
// copy of the pixels it asks for and the palette they are drawn with. A
// sprite whose link v1RequestedPixels refuses (out of range, self, a chain
// that never reaches pixels) is left as is and the first such error is
// returned along with the slice, so a caller that must refuse them
// (SerializeV1) can, and one that repairs the slice (RemoveV1Sprite) can go
// on.
func v1ReadableLinks(sprites []V1WriteSprite) ([]V1WriteSprite, error) {
	var firstErr error
	out := make([]V1WriteSprite, len(sprites))
	copy(out, sprites)
	var resolver *v1WriteResolver
	for i, s := range out {
		if len(s.PixelData) > 0 {
			continue
		}
		want, err := v1RequestedPixels(out, i)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if s.LinkedIndex >= 0 && s.LinkedIndex < i {
			continue
		}
		if resolver == nil {
			resolver = newV1WriteResolver(out)
		}
		resolver.resolveUpTo(i)
		// the palette of the sprite it links to, drawn by a copy that owns it
		target := v1WriteTarget(out, i)
		s.PixelData, s.LinkedIndex = want, 0
		s.SharedPalette, s.Palette = false, resolver.views[target].pal
		if len(s.Palette) != V1PaletteBlockSize {
			s.SharedPalette, s.Palette = true, nil
		}
		out[i] = s
		resolver.resolve(i)
	}
	return out, firstErr
}

// v1WriteTarget is the sprite with bytes a chain of links starting at sprite k reaches.
func v1WriteTarget(sprites []V1WriteSprite, k int) int {
	for steps := 0; steps <= len(sprites); steps++ {
		if len(sprites[k].PixelData) > 0 {
			return k
		}
		k = sprites[k].LinkedIndex
	}
	return k
}

// writeV1Header writes the fixed 512-byte .sff v1 file header.
func writeV1Header(w io.Writer, version [4]byte, sharedPalette bool, groupCount, imageCount int, offsets []uint32) error {
	header := make([]byte, headerSize)
	copy(header[0:12], v1Signature)
	copy(header[12:16], version[:])
	binary.LittleEndian.PutUint32(header[16:20], uint32(groupCount))
	binary.LittleEndian.PutUint32(header[20:24], uint32(imageCount))
	firstOffset := uint32(0)
	if len(offsets) > 0 {
		firstOffset = offsets[0]
	}
	binary.LittleEndian.PutUint32(header[24:28], firstOffset)
	// header[28:32] is the subfile header length, unused by ParseV1, left 0.
	if sharedPalette {
		header[32] = 1
	}
	// header[33:512] (reserved + comment) is left zeroed.

	_, err := w.Write(header)
	if err != nil {
		return fmt.Errorf("sff: v1: writing header: %w", err)
	}
	return nil
}

// writeV1Subheader writes one sprite's fixed 32-byte .sff v1 subheader.
// length is the sprite's full declared Length (pixel data plus its own
// trailing palette block, when it has one — see v1Length),
// not simply len(s.PixelData).
func writeV1Subheader(w io.Writer, next, length uint32, s V1WriteSprite) error {
	sub := make([]byte, subheaderSize)
	binary.LittleEndian.PutUint32(sub[0:4], next)
	binary.LittleEndian.PutUint32(sub[4:8], length)
	binary.LittleEndian.PutUint16(sub[8:10], uint16(int16(s.AxisX)))
	binary.LittleEndian.PutUint16(sub[10:12], uint16(int16(s.AxisY)))
	binary.LittleEndian.PutUint16(sub[12:14], uint16(s.Group))
	binary.LittleEndian.PutUint16(sub[14:16], uint16(s.Image))
	binary.LittleEndian.PutUint16(sub[16:18], uint16(s.LinkedIndex))
	if s.SharedPalette {
		sub[18] = 1
	}
	// sub[19:32] is subheader padding, left zeroed.

	_, err := w.Write(sub)
	return err
}
