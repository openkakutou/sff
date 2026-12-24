package sff

import (
	"fmt"
	"image/color"
	"io"
)

// SpritePixelDimensionLimit guards ResolveSpritePixels against a corrupt or
// adversarial .sff file declaring an implausibly large sprite: unlike the
// rest of this package's decode path, ResolveSpritePixels is reachable
// directly from untrusted caller-supplied bytes (the WASM boundary, see
// cmd/wasm and .vibe/decisions/013-wasm-sprite-pixel-resolution-batched-stateless-contract.md).
// 4096 per axis comfortably exceeds every known real MUGEN/Ikemen sprite
// (typically well under 1024x1024).
const SpritePixelDimensionLimit = 4096

// ResolveSpritePixels resolves the sprite identified by (group, image)
// within a .sff file — version 1 or 2, auto-detected the same way Load
// is — to its final on-screen RGBA pixels: decoding its pixel data,
// resolving its palette (or using override in its place, if non-nil), and
// applying that palette. override is ignored for a v2 direct-color sprite
// (PNG24/PNG32) and for a v1 3-plane (24-bit) PCX sprite, which have no
// palette of their own to replace; the latter's pixels equal to its
// top-left pixel are transparent (see
// .vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md).
//
// Returns a descriptive error, prefixed "sprite not found: " specifically
// when no sprite matches (group, image) — distinct from every other
// failure (malformed file, corrupt pixel/palette data, an implausibly
// large declared size) — so a caller iterating candidate sprites (e.g.
// browsing a sheet) can tell "doesn't exist" apart from "something is
// broken" without parsing the rest of the message. See
// .vibe/decisions/013-wasm-sprite-pixel-resolution-batched-stateless-contract.md.
//
// A v2 sprite with no pixel data of its own is drawn with the pixels, size
// and colour depth of the earlier sprite it links to (followed through
// further links), with its own palette bank; a link that goes nowhere is an
// error, not a missing sprite.
func ResolveSpritePixels(r io.ReaderAt, group, image int, override *Palette) ([]color.RGBA, int, int, error) {
	isV2, err := detectVersion(r)
	if err != nil {
		return nil, 0, 0, err
	}
	if isV2 {
		return resolveSpritePixelsV2(r, group, image, override)
	}
	return resolveSpritePixelsV1(r, group, image, override)
}

// ResolveCharacterSpritePixels is ResolveSpritePixels for a character's
// sprite drawn with its selected .act palette, as Ikemen GO does
// (char.go:4762-4800, commit 54d4148a): in an SFF v1 sheet the .act takes
// the place of the first palette, so the sprites using it (sprite 0's, and
// every sprite sharing it) take the .act's colours, while a sprite with its
// own palette keeps it. A nil act draws the sheet's own palettes.
//
// shortcut: an SFF v2 sheet keeps its own palettes; Ikemen GO selects among
// them by the palette number, which is its first by default.
func ResolveCharacterSpritePixels(r io.ReaderAt, group, image int, act *Palette) ([]color.RGBA, int, int, error) {
	isV2, err := detectVersion(r)
	if err != nil {
		return nil, 0, 0, err
	}
	if isV2 {
		return resolveSpritePixelsV2(r, group, image, nil)
	}
	table, err := ParseV1(r)
	if err != nil {
		return nil, 0, 0, err
	}
	i, ok := table.Index(group, image)
	if !ok {
		return nil, 0, 0, fmt.Errorf("sprite not found: no sprite at group %d, image %d", group, image)
	}
	var override *Palette
	if act != nil && table.RecolouredByPaletteFile(i) {
		override = act
	}
	return resolveV1Sprite(table, r, i, override)
}

// v1PaletteOwner is the index of the sprite whose embedded palette sprite i
// uses, -1 when it has none.
func v1PaletteOwner(table *V1SpriteTable, i int) int {
	return v1PaletteSource(table, i)
}

func resolveSpritePixelsV1(r io.ReaderAt, group, image int, override *Palette) ([]color.RGBA, int, int, error) {
	table, err := ParseV1(r)
	if err != nil {
		return nil, 0, 0, err
	}
	i, ok := table.Index(group, image)
	if !ok {
		return nil, 0, 0, fmt.Errorf("sprite not found: no sprite at group %d, image %d", group, image)
	}
	return resolveV1Sprite(table, r, i, override)
}

func resolveV1Sprite(table *V1SpriteTable, r io.ReaderAt, i int, override *Palette) ([]color.RGBA, int, int, error) {
	img, err := ResolveV1Pixels(table, r, i)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sff: resolving sprite pixels: %w", err)
	}
	if err := checkSpriteDimensions(img.Width, img.Height); err != nil {
		return nil, 0, 0, err
	}

	// A 3-plane PCX sprite already carries its own colors (decision 022):
	// no palette or override applies. Its background is a solid key color,
	// taken from the top-left pixel and made transparent.
	if img.BytesPerPixel == 3 {
		return threePlanePixelsToRGBA(img), img.Width, img.Height, nil
	}

	pal, err := ResolveV1Palette(table, r, i, override)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sff: resolving sprite palette: %w", err)
	}

	return ResolvePixels(img.Pixels, pal, AlphaForceTransparentAtIndexZero), img.Width, img.Height, nil
}

func resolveSpritePixelsV2(r io.ReaderAt, group, image int, override *Palette) ([]color.RGBA, int, int, error) {
	table, err := ParseV2(r)
	if err != nil {
		return nil, 0, 0, err
	}
	i, ok := table.Index(group, image)
	if !ok {
		return nil, 0, 0, fmt.Errorf("sprite not found: no sprite at group %d, image %d", group, image)
	}
	return resolveV2Sprite(table, r, i, override)
}

// resolveV2Sprite resolves sprite i of table to its RGBA pixels. A sprite
// with no pixel data of its own takes its owner's pixels, size and colour
// depth but keeps its own palette bank, as Ikemen GO does (image.go
// shareCopy, commit 54d4148a; the axis is never read here).
func resolveV2Sprite(table *V2SpriteTable, r io.ReaderAt, i int, override *Palette) ([]color.RGBA, int, int, error) {
	own := table.Sprites[i]
	e, err := v2PixelOwner(table, i)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sff: sprite (group %d, image %d): %w", own.Group, own.Image, err)
	}
	if err := checkSpriteDimensions(e.Width, e.Height); err != nil {
		return nil, 0, 0, err
	}

	if err := checkDataLength("v2 sprite", e.Length); err != nil {
		return nil, 0, 0, err
	}
	raw := make([]byte, e.Length)
	if _, err := r.ReadAt(raw, e.Offset); err != nil {
		return nil, 0, 0, fmt.Errorf("sff: reading sprite pixel data: %w", err)
	}
	img, err := DecodeV2Sprite(e.Format, e.Width, e.Height, e.ColorDepth, raw)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sff: decoding sprite pixel data: %w", err)
	}

	// A direct-color sprite (PNG24/PNG32) already carries its own colors —
	// no palette bank/override applies, since there is no palette to
	// replace.
	if img.BytesPerPixel != 1 {
		return directColorPixelsToRGBA(img), img.Width, img.Height, nil
	}

	// a bank index out of range gives the first bank (PaletteList.Get in Ikemen GO)
	bank := own.PaletteIndex
	if bank < 0 || bank >= len(table.Palettes) {
		bank = 0
	}
	pal, err := ResolveV2Palette(table, r, bank, override)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("sff: resolving sprite palette: %w", err)
	}

	// Every indexed v2 format draws through the palette's own alpha, as
	// Ikemen GO does; the SFF v2.0.0.0 alpha rule is already in pal.
	return ResolvePixels(img.Pixels, pal, AlphaLiteral), img.Width, img.Height, nil
}

// v2PixelOwner is the entry holding the pixel data sprite i draws: itself
// when it stores data, otherwise the owner of the sprite it links to. Ikemen
// GO only follows a link to an earlier sprite (image.go loadSff); a link to
// itself, to a later sprite or past the table goes nowhere and is an error.
func v2PixelOwner(table *V2SpriteTable, i int) (V2SpriteEntry, error) {
	for table.Sprites[i].Length == 0 {
		link := table.Sprites[i].LinkedIndex
		if link < 0 || link >= i {
			return V2SpriteEntry{}, fmt.Errorf("v2 sprite %d has no pixel data and links to sprite %d, which is not an earlier sprite of the %d in the table", i, link, len(table.Sprites))
		}
		i = link
	}
	return table.Sprites[i], nil
}

// threePlanePixelsToRGBA converts a decoded 3-plane PCXImage into
// []color.RGBA, opaque except every pixel equal to the top-left pixel's
// color, which is fully transparent. See
// .vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md.
func threePlanePixelsToRGBA(img *PCXImage) []color.RGBA {
	n := img.Width * img.Height
	out := make([]color.RGBA, n)
	key := color.RGBA{R: img.Pixels[0], G: img.Pixels[1], B: img.Pixels[2], A: 255}
	for i := 0; i < n; i++ {
		c := color.RGBA{R: img.Pixels[i*3], G: img.Pixels[i*3+1], B: img.Pixels[i*3+2], A: 255}
		if c != key {
			out[i] = c
		}
	}
	return out
}

// directColorPixelsToRGBA converts a decoded direct-color V2Image (24-bit
// RGB or 32-bit RGBA, per img.BytesPerPixel) into the same row-major
// []color.RGBA shape ResolvePixels produces for indexed sprites, so both
// paths return one common shape to their caller.
func directColorPixelsToRGBA(img *V2Image) []color.RGBA {
	n := img.Width * img.Height
	out := make([]color.RGBA, n)
	for i := 0; i < n; i++ {
		switch img.BytesPerPixel {
		case 4:
			out[i] = color.RGBA{R: img.Pixels[i*4], G: img.Pixels[i*4+1], B: img.Pixels[i*4+2], A: img.Pixels[i*4+3]}
		case 3:
			out[i] = color.RGBA{R: img.Pixels[i*3], G: img.Pixels[i*3+1], B: img.Pixels[i*3+2], A: 255}
		}
	}
	return out
}

// checkSpriteDimensions rejects a declared sprite size whose total pixel
// area exceeds SpritePixelDimensionLimit squared, so a corrupt or
// adversarial file produces a reported error instead of an attempt to
// allocate an implausibly large pixel buffer.
//
// Area-based, not per-axis: a real-file corpus scan (backlog item 007)
// found legitimate MUGEN/Ikemen sprites with one axis far beyond
// SpritePixelDimensionLimit but a tiny other axis — extreme-aspect-ratio
// "filmstrip" sprites (e.g. 17637x249), not corrupt data — that a per-axis
// check rejected outright even though their total pixel count is a small
// fraction of what SpritePixelDimensionLimit x SpritePixelDimensionLimit
// already allows. The guarantee this function exists for (bounding the
// buffer ResolveSpritePixels allocates) only ever depended on total area,
// never on either axis independently, so tightening one dimension while
// loosening the other preserves the exact same worst-case allocation size.
// See .vibe/decisions/016-sprite-dimension-limit-is-area-based-not-per-axis.md.
func checkSpriteDimensions(width, height int) error {
	const maxArea = int64(SpritePixelDimensionLimit) * int64(SpritePixelDimensionLimit)
	if int64(width)*int64(height) > maxArea {
		return fmt.Errorf("sff: declared sprite size %dx%d exceeds the %d-pixel area limit (%dx%d)", width, height, maxArea, SpritePixelDimensionLimit, SpritePixelDimensionLimit)
	}
	return nil
}
