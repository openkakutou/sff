package sff

import (
	"fmt"
	"image/color"
	"io"
)

// V1PaletteBlockSize is the fixed size, in bytes, of a .sff v1 sprite's
// embedded 256-color RGB palette block.
const V1PaletteBlockSize = 768

// Palette is a resolved 256-entry RGBA color table, indexed by a decoded
// sprite's palette index bytes (PCXImage.Pixels / V2Image.Pixels with
// BytesPerPixel: 1).
//
// It is kept separate from PCXImage/V2Image/Sprite — the read-path
// pure-data types — as an explicit opt-in helper, mirroring how DecodePCX
// and DecodeV2Sprite are already separate from Load; see
// .vibe/decisions/008-palette-resolution-api-shape.md.
type Palette [256]color.RGBA

// SetColor edits p's color at index to (r, g, b, a). index and every color
// component must be in [0, 255]; SetColor returns a descriptive error and
// leaves p unchanged instead of silently wrapping or clamping an
// out-of-range value the way a direct uint8(v) conversion would (e.g.
// uint8(300) silently becomes 44). This is the validated entry point for
// editing a Palette from caller-supplied integers — e.g. a UI or the
// eventual WASM/JS bridge — where values arrive as plain ints, not
// already-safe uint8s.
func (p *Palette) SetColor(index, r, g, b, a int) error {
	if index < 0 || index >= len(p) {
		return fmt.Errorf("sff: palette: SetColor: index %d out of range [0, %d]", index, len(p)-1)
	}
	for _, comp := range [...]struct {
		name string
		v    int
	}{{"r", r}, {"g", g}, {"b", b}, {"a", a}} {
		if comp.v < 0 || comp.v > 255 {
			return fmt.Errorf("sff: palette: SetColor: component %s=%d out of range [0, 255]", comp.name, comp.v)
		}
	}
	p[index] = color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}
	return nil
}

// AlphaRule selects how ResolvePixels determines a resolved pixel's alpha
// channel at palette index 0. The reference decoder this package tracks
// applies one rule per file version: PCX (v1) forces it, v2 indexed
// sprites use the palette as resolved (see ResolveV2Palette).
type AlphaRule int

const (
	// AlphaForceTransparentAtIndexZero forces palette index 0 to resolve to
	// fully transparent ((0,0,0,0)), regardless of the palette's own stored
	// value there. Used by PCX (v1) decoded pixel data.
	AlphaForceTransparentAtIndexZero AlphaRule = iota
	// AlphaLiteral uses the palette's own stored alpha value unmodified,
	// including at index 0. Used by every indexed v2 format (raw, PNG8, RLE8,
	// RLE5, LZ5).
	AlphaLiteral
)

// ResolvePixels resolves a row-major palette-index pixel buffer — as
// decoded by DecodePCX or DecodeV2Sprite for an indexed pixel format
// (BytesPerPixel: 1) — against palette into a row-major buffer of final
// RGBA colors, one per index, applying rule to determine index 0's alpha.
func ResolvePixels(indices []byte, palette Palette, rule AlphaRule) []color.RGBA {
	pixels := make([]color.RGBA, len(indices))
	for i, idx := range indices {
		c := palette[idx]
		if rule == AlphaForceTransparentAtIndexZero && idx == 0 {
			c = color.RGBA{}
		}
		pixels[i] = c
	}
	return pixels
}

// DecodeV1Palette decodes a .sff v1 sprite's embedded palette block — 256
// RGB triplets (3 bytes/color), always opaque — into a Palette. data must
// be exactly V1PaletteBlockSize (768) bytes: the palette block itself, not
// the sprite's pixel data it follows (see ResolveV1Palette, which locates
// it within a sprite's raw file bytes).
func DecodeV1Palette(data []byte) (Palette, error) {
	if len(data) != V1PaletteBlockSize {
		return Palette{}, fmt.Errorf("sff: v1 palette block is %d bytes, want exactly %d", len(data), V1PaletteBlockSize)
	}

	var p Palette
	for i := range p {
		p[i] = color.RGBA{R: data[i*3], G: data[i*3+1], B: data[i*3+2], A: 255}
	}
	return p, nil
}

// ResolveV1Palette resolves the palette used by sprite index i in table,
// replicating the reference decoder's exact inheritance rule (see
// .vibe/decisions/011-v1-sprite-linking-and-palette-inheritance-rules.md):
// a sprite that does not share (SharedPalette == false) decodes its own
// embedded block; one that does share inherits table index 0's own
// resolved palette when it is itself (Group 0, Image 0), or the
// immediately preceding sprite's resolved palette otherwise. Table index 0
// always decodes its own block regardless of its own SharedPalette bit —
// there is no earlier sprite for it to inherit from.
//
// A zero-length entry (Length == 0 — a "copy" sprite with no pixel data of
// its own either, see resolveV1Pixels) always inherits the immediately
// preceding sprite's resolved palette instead, regardless of its own
// SharedPalette bit or (Group, Image): confirmed against the reference
// decoder's own source, which never reads a palette block for a
// zero-length entry — real corpus files carry zero-length entries not
// explicitly marked SharedPalette, which the SharedPalette-only rule above
// would wrongly treat as required to own a full embedded block.
//
// An owning sprite's embedded block is read via r from the last
// V1PaletteBlockSize bytes of its own declared [Offset, Offset+Length)
// span, not a suffix starting right after it: a v1 sprite's declared
// Length includes its own trailing palette block when it owns one,
// confirmed against real, unmodified .sff v1 files — see
// .vibe/decisions/012-v1-palette-block-lives-inside-declared-length.md.
//
// A 3-plane (direct RGB) sprite owns no palette block (decision 022), but
// this function does not detect that. With a declared Length of at least
// V1PaletteBlockSize it returns the last V1PaletteBlockSize bytes of the
// sprite's pixel data as a meaningless palette, without error (as Ikemen GO
// reads the same tail bytes). A non-shared 3-plane sprite with a shorter
// Length gets the usual "smaller than the 768-byte palette block" error. A
// sprite inheriting from a 3-plane one gets whatever its source gets
// (palette or error). Callers check PCXImage.BytesPerPixel (from ResolveV1Pixels)
// first and ignore the palette when it is 3; ResolveSpritePixels does so.
//
// If override is non-nil, it is returned immediately instead — a caller-
// supplied external palette (see DecodeExternalPalette) used in place of
// the sprite's own, bypassing the table lookup entirely. See
// .vibe/decisions/010-external-palette-override-api-shape.md.
func ResolveV1Palette(table *V1SpriteTable, r io.ReaderAt, i int, override *Palette) (Palette, error) {
	if override != nil {
		return *override, nil
	}
	if i < 0 || i >= len(table.Sprites) {
		return Palette{}, fmt.Errorf("sff: v1 palette: sprite index %d out of range (have %d sprites)", i, len(table.Sprites))
	}
	return resolveV1Palette(table, r, i)
}

func resolveV1Palette(table *V1SpriteTable, r io.ReaderAt, i int) (Palette, error) {
	src := v1PaletteSource(table, i)
	if src < 0 {
		return Palette{}, fmt.Errorf("sff: v1 palette: sprite %d links to no earlier sprite and has no palette", i)
	}
	_, offset, err := v1Block(table, r, src)
	if err != nil {
		return Palette{}, fmt.Errorf("sff: v1 palette: sprite %d: %w", i, err)
	}
	// A first sprite shorter than a palette block has it before its own bytes,
	// in whatever the file holds there, as Ikemen GO reads it.
	if offset < 0 {
		return Palette{}, fmt.Errorf("sff: v1 palette: sprite %d: its palette block would start before the file", src)
	}
	block := make([]byte, V1PaletteBlockSize)
	if err := readFullAt(r, block, offset); err != nil {
		return Palette{}, fmt.Errorf("sff: v1 palette: reading sprite %d's embedded palette block: %w", src, err)
	}
	return DecodeV1Palette(block)
}

// EncodeV1Palette encodes p into a V1PaletteBlockSize-byte (768) v1 embedded
// palette block — 256 RGB triplets, 3 bytes/color — the exact inverse of
// DecodeV1Palette. Alpha is ignored: a v1 embedded palette has no on-disk
// alpha channel (DecodeV1Palette always resolves it to opaque), so encoding
// two palettes that differ only in alpha produces identical bytes.
func EncodeV1Palette(p Palette) []byte {
	data := make([]byte, V1PaletteBlockSize)
	for i, c := range p {
		data[i*3] = c.R
		data[i*3+1] = c.G
		data[i*3+2] = c.B
	}
	return data
}

// externalPaletteSize is the fixed size, in bytes, of an external .act
// palette file (256 RGB triplets, 3 bytes/color) — numerically the same as
// V1PaletteBlockSize, but named separately since it is a distinct on-disk
// concept (a standalone recolor file, not a sprite's own embedded palette).
const externalPaletteSize = 768

// photoshopActSize is a Photoshop-saved .act: the 768-byte palette followed
// by a 4-byte trailer (color count, transparent index) that is ignored, as
// Ikemen GO ignores it. See .vibe/decisions/023.
const photoshopActSize = externalPaletteSize + 4

// DecodeExternalPalette decodes an external MUGEN/Ikemen .act palette file
// (256 RGB triplets, always opaque on disk) into a Palette, reproducing
// convertExternalPaletteToRGBA.mjs's two quirks: the file stores its 256
// triplets in reverse index order — the first triplet becomes palette index
// 255, the last becomes index 0 — and only the resulting index 0 is forced
// to fully transparent (alpha 0); every other entry stays opaque. data must
// be externalPaletteSize (768) bytes, or photoshopActSize (772) bytes whose
// 4-byte trailer is ignored.
func DecodeExternalPalette(data []byte) (Palette, error) {
	if len(data) != externalPaletteSize && len(data) != photoshopActSize {
		return Palette{}, fmt.Errorf("sff: external .act palette is %d bytes, want %d (or %d with a Photoshop trailer)", len(data), externalPaletteSize, photoshopActSize)
	}

	var p Palette
	for i := 0; i < 256; i++ {
		p[255-i] = color.RGBA{R: data[i*3], G: data[i*3+1], B: data[i*3+2], A: 255}
	}
	p[0].A = 0
	return p, nil
}

// EncodeExternalPalette encodes p into a standalone externalPaletteSize-byte
// (768) MUGEN/Ikemen .act palette file buffer — the exact inverse of
// DecodeExternalPalette's index reversal. Alpha is ignored: like v1's
// embedded palette, an .act file has no on-disk alpha channel and always
// stores opaque triplets, so p's own alpha values (including the forced-
// transparent index 0 DecodeExternalPalette produces) are not written back.
func EncodeExternalPalette(p Palette) []byte {
	data := make([]byte, externalPaletteSize)
	for i := 0; i < 256; i++ {
		c := p[255-i]
		data[i*3] = c.R
		data[i*3+1] = c.G
		data[i*3+2] = c.B
	}
	return data
}

// DecodeV2Palette decodes a .sff v2 palette bank's raw color data — already
// stored as RGBA on disk, 4 bytes/color, unlike v1's opaque-only RGB
// triplets — into a Palette, with the bytes exactly as stored (the SFF
// v2.0.0.0 alpha rule is applied by ResolveV2Palette, not here). data's length must be a multiple of 4 and
// declare at most 256 colors; any entries beyond the declared color count
// are left at their zero value (fully transparent black).
func DecodeV2Palette(data []byte) (Palette, error) {
	if len(data)%4 != 0 {
		return Palette{}, fmt.Errorf("sff: v2 palette color data length %d is not a multiple of 4", len(data))
	}
	count := len(data) / 4
	if count > 256 {
		return Palette{}, fmt.Errorf("sff: v2 palette color data declares %d colors, more than the maximum 256", count)
	}

	var p Palette
	for i := 0; i < count; i++ {
		p[i] = color.RGBA{R: data[i*4], G: data[i*4+1], B: data[i*4+2], A: data[i*4+3]}
	}
	return p, nil
}

// EncodeV2Palette encodes the first colorCount colors of p into v2 palette
// bank color data — RGBA, 4 bytes/color — the exact inverse of
// DecodeV2Palette. colorCount must be between 0 and 256 inclusive; entries
// of p beyond colorCount are not written, mirroring how DecodeV2Palette
// leaves entries beyond its own declared count at their zero value.
func EncodeV2Palette(p Palette, colorCount int) ([]byte, error) {
	if colorCount < 0 || colorCount > 256 {
		return nil, fmt.Errorf("sff: v2 palette: colorCount %d out of range [0, 256]", colorCount)
	}

	data := make([]byte, colorCount*4)
	for i := 0; i < colorCount; i++ {
		c := p[i]
		data[i*4] = c.R
		data[i*4+1] = c.G
		data[i*4+2] = c.B
		data[i*4+3] = c.A
	}
	return data, nil
}

// ResolveV2Palette resolves the palette bank at index within table.Palettes
// to its final Palette: its own RGBA color data (read via r) when it
// stores one (Length > 0), or the colors of the bank its LinkedIndex points
// to otherwise — following the chain across further zero-length banks if
// needed. When the file is SFF v2.0.0.0 (table.Header.Version[1] == 0),
// the stored alpha is ignored like Ikemen GO does: index 0 comes back
// transparent and every other index opaque; other versions keep the stored
// alpha. A link chain that is out of range or cycles back on itself
// returns a descriptive error instead of looping or panicking, mirroring
// v1 linked-sprite resolution (ResolveV1Pixels).
//
// If override is non-nil, it is returned immediately instead — a caller-
// supplied external palette (see DecodeExternalPalette) used in place of
// the bank's own, bypassing the table lookup entirely. See
// .vibe/decisions/010-external-palette-override-api-shape.md.
func ResolveV2Palette(table *V2SpriteTable, r io.ReaderAt, index int, override *Palette) (Palette, error) {
	if override != nil {
		return *override, nil
	}
	return resolveV2Palette(table, r, index, nil)
}

// v2PaletteSource returns the bank whose own colours bank index uses, as
// Ikemen GO's loadPalettes gives them: a bank whose key (group, number) an
// earlier bank has gets the colours of that bank, a bank without colours the
// colours of the bank it links to, and a link that is not an earlier bank
// gives the first bank. -1 when no bank at the end of that walk has colours.
func v2PaletteSource(table *V2SpriteTable, index int) int {
	for {
		bank := table.Palettes[index]
		for j := 0; j < index; j++ {
			if table.Palettes[j].Group == bank.Group && table.Palettes[j].Number == bank.Number {
				index = j
				bank = table.Palettes[j]
				break
			}
		}
		if bank.Length > 0 {
			return index
		}
		switch {
		case bank.LinkedIndex >= 0 && bank.LinkedIndex < index:
			index = bank.LinkedIndex
		case index > 0:
			index = 0
		default:
			return -1
		}
	}
}

func resolveV2Palette(table *V2SpriteTable, r io.ReaderAt, index int, seen map[int]bool) (Palette, error) {
	if index < 0 || index >= len(table.Palettes) {
		return Palette{}, fmt.Errorf("sff: v2 palette: bank index %d out of range (have %d banks)", index, len(table.Palettes))
	}
	source := v2PaletteSource(table, index)
	if source < 0 {
		return Palette{}, fmt.Errorf("sff: v2 palette: bank %d has no colours and no earlier bank to take them from", index)
	}
	e := table.Palettes[source]
	if err := checkDataLength("v2 palette bank", e.Length); err != nil {
		return Palette{}, err
	}
	raw := make([]byte, e.Length)
	if _, err := r.ReadAt(raw, e.Offset); err != nil {
		return Palette{}, fmt.Errorf("sff: v2 palette: reading bank %d color data: %w", source, err)
	}
	// Ikemen GO reads at most 256 whole colours (Sff.ReadPalette)
	p, err := DecodeV2Palette(raw[:min(len(raw)/4*4, 4*256)])
	if err != nil {
		return Palette{}, err
	}
	if table.Header.forcesPaletteAlpha() {
		forceV2000Alpha(&p)
	}
	return p, nil
}

// forceV2000Alpha applies the SFF v2.0.0.0 palette rule: index 0 fully
// transparent, every other index fully opaque, RGB untouched.
func forceV2000Alpha(p *Palette) {
	for i := range p {
		p[i].A = 255
	}
	p[0].A = 0
}
