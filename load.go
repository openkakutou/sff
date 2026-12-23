package sff

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
)

// v1MaxPixelCount matches the reference decoder's own guard against
// corrupt PCX header dimensions: a declared width*height at or beyond this
// (the theoretical maximum for 16-bit-bounded PCX header fields) indicates
// unusable sprite metadata, not a real image — real .sff v1 sprites never
// approach this size. Falling back to a synthetic, fully-transparent 1x1
// image (rather than erroring, or attempting to allocate a pixel buffer
// sized from untrusted header bytes) matches the reference project's own
// behavior for this case; palette index 0 always resolves to fully
// transparent under AlphaForceTransparentAtIndexZero, so the specific
// fallback pixel value does not otherwise matter. See
// .vibe/decisions/011-v1-sprite-linking-and-palette-inheritance-rules.md.
const v1MaxPixelCount int64 = 65536 * 65536

// peekPCXDimensions reads a PCX image's declared width/height directly from
// its 128-byte header (the same four fields DecodePCX itself reads), without
// RLE-decoding any scanline data — cheap enough to call before deciding
// whether decoding the rest is worthwhile at all. ok is false if data is too
// short to contain a header or its bounds are inverted (DecodePCX will
// produce its own descriptive error for that case).
func peekPCXDimensions(data []byte) (width, height int, ok bool) {
	if len(data) < pcxHeaderSize {
		return 0, 0, false
	}
	xmin := int(binary.LittleEndian.Uint16(data[4:6]))
	ymin := int(binary.LittleEndian.Uint16(data[6:8]))
	xmax := int(binary.LittleEndian.Uint16(data[8:10]))
	ymax := int(binary.LittleEndian.Uint16(data[10:12]))
	if xmax < xmin || ymax < ymin {
		return 0, 0, false
	}
	return xmax - xmin + 1, ymax - ymin + 1, true
}

// signaturePeekSize is the number of leading bytes Load reads to identify a
// file: the 12-byte signature both .sff versions share, plus the 4 version
// bytes that distinguish them (see ParseV2's Version[3] check).
const signaturePeekSize = 16

// Load reads a full MUGEN/Ikemen GO .sff file from r — version 1 or version
// 2, auto-detected from the file's own signature and version bytes — and
// assembles it into the shared read-path SpriteGroup model. No image is
// decoded: one that cannot be is reported when it is resolved
// (.vibe/decisions/027-v1-load-reads-sizes-from-the-image-headers.md).
//
// v1's sprite table carries no width/height (see
// .vibe/decisions/004-sff-v1-table-is-a-separate-low-level-type.md): Load
// reads them from each sprite's PCX header, resolving a linked
// sprite (one with no pixel data of its own) to its link target first; a
// self- or forward-reference falls back to the sprite's own data. v1's
// table has no numeric palette reference, so Sprite.Palette numbers palette
// owners in table order and inheriting sprites repeat their source's number
// (rule: see ResolveV1Palette).
//
// v2's sprite table already carries width/height and an explicit palette
// bank index, so each V2SpriteEntry maps directly to a Sprite without
// decoding any pixel data.
func Load(r io.ReaderAt) ([]SpriteGroup, error) {
	isV2, err := detectVersion(r)
	if err != nil {
		return nil, err
	}
	if isV2 {
		return loadV2(r)
	}
	return loadV1(r)
}

// detectVersion peeks at a .sff file's own signature and version bytes to
// tell v1 and v2 files apart, the same way Load and ResolveSpritePixels
// both need to before picking which version-specific parser to use.
func detectVersion(r io.ReaderAt) (isV2 bool, err error) {
	peek := make([]byte, signaturePeekSize)
	if _, err := r.ReadAt(peek, 0); err != nil {
		return false, fmt.Errorf("sff: reading file header: %w", err)
	}
	if sig := string(peek[0:12]); sig != v1Signature {
		return false, fmt.Errorf("sff: not a .sff file: unexpected signature %q", sig)
	}

	// verhi (the version's high byte) is stored at this offset and is 2
	// only for a v2 file — matches ParseV2's own check.
	return peek[15] == 2, nil
}

// loadV1 assembles a v1 .sff file's sprite table into SpriteGroups,
// reading each sprite's dimensions from its PCX header and
// numbering each sprite's palette by the same inheritance rule
// ResolveV1Palette uses (see v1PaletteSource).
func loadV1(r io.ReaderAt) ([]SpriteGroup, error) {
	table, err := ParseV1(r)
	if err != nil {
		return nil, err
	}

	sprites := make([]Sprite, len(table.Sprites))
	paletteNumbers := make([]int, len(table.Sprites))
	pixelOwners := make([]int, len(table.Sprites))
	for i := range pixelOwners {
		pixelOwners[i] = -1
	}
	nextPaletteNumber := 0
	for i, e := range table.Sprites {
		if src := v1PaletteSource(table, i); src == i {
			paletteNumbers[i] = nextPaletteNumber
			nextPaletteNumber++
		} else {
			paletteNumbers[i] = paletteNumbers[src]
		}

		width, height, err := loadV1SpriteSize(table, r, i, sprites, pixelOwners)
		if err != nil {
			return nil, fmt.Errorf("sff: sprite %d (group %d, image %d): %w", i, e.Group, e.Image, err)
		}

		sprites[i] = Sprite{
			Group:   e.Group,
			Image:   e.Image,
			Width:   width,
			Height:  height,
			AxisX:   e.AxisX,
			AxisY:   e.AxisY,
			Palette: paletteNumbers[i],
		}
	}

	return groupSprites(sprites), nil
}

// loadV1SpriteSize returns sprite i's dimensions and records its pixel owner
// in pixelOwners. A sprite that owns its pixels reads their header; any other
// sprite shares its owner's image, whose dimensions are already in sprites.
// This keeps Load linear however long a zero-length chain is.
func loadV1SpriteSize(table *V1SpriteTable, r io.ReaderAt, i int, sprites []Sprite, pixelOwners []int) (int, int, error) {
	owner, err := v1PixelOwner(table, i, pixelOwners)
	if err != nil {
		return 0, 0, err
	}
	pixelOwners[i] = owner
	if owner != i {
		return sprites[owner].Width, sprites[owner].Height, nil
	}
	length, header, err := v1ImageData(table, r, i)
	if err != nil {
		return 0, 0, err
	}
	if v1DeclaresNoRealImage(header) {
		return 1, 1, nil
	}
	h, err := parsePCXHeader(header)
	if err != nil {
		return 0, 0, err
	}
	if length == pcxHeaderSize {
		return 0, 0, errNoPCXData
	}
	return h.width, h.height, nil
}

// ResolveV1Pixels resolves sprite index i's actual decoded PCX pixel data —
// following v1's sprite-linking rule so a caller (e.g. a future editor
// wanting a sprite's real image, not just its dimensions the way loadV1
// uses this internally) gets the same result Load itself would derive
// dimensions from, without having to reimplement the linking rule.
// Mirrors ResolveV1Palette's public shape.
//
// A 3-plane (direct RGB) sprite comes back with BytesPerPixel 3 and no
// palette: callers check PCXImage.BytesPerPixel before pairing the pixels
// with ResolveV1Palette (see its doc comment).
func ResolveV1Pixels(table *V1SpriteTable, r io.ReaderAt, i int) (*PCXImage, error) {
	if i < 0 || i >= len(table.Sprites) {
		return nil, fmt.Errorf("sff: v1 pixels: sprite index %d out of range (have %d sprites)", i, len(table.Sprites))
	}
	return resolveV1Pixels(table, r, i)
}

// resolveV1Pixels returns the decoded PCX pixel data belonging to sprite
// index i in table (owner walk, then decode).
func resolveV1Pixels(table *V1SpriteTable, r io.ReaderAt, i int) (*PCXImage, error) {
	owner, err := v1PixelOwner(table, i, nil)
	if err != nil {
		return nil, err
	}
	return decodeV1Pixels(table, r, owner)
}

// v1PixelOwner returns the index of the sprite whose own PCX data sprite
// index i in table resolves to, replicating the reference decoder's exact linking rule
// (see .vibe/decisions/011-v1-sprite-linking-and-palette-inheritance-rules.md):
// a sprite with no pixel data of its own (Length == 0) always inherits the
// immediately preceding table entry's already-resolved image — its own
// LinkedIndex field, despite being stored, is not consulted for this case.
// A sprite that does carry its own pixel data (Length > 0) uses it as-is
// unless its own LinkedIndex is a genuine backward reference (strictly less
// than i, and not 0): a self- or forward-reference (LinkedIndex >= i) is
// treated as "no link" and falls back to the sprite's own data, the same
// as a LinkedIndex of exactly 0 always does (0 can never be a real link
// target through this field — matching the reference decoder, an
// unavoidable format quirk, not a bug in this package).
//
// When pixelOwners is non-nil, pixelOwners[j] >= 0 is the already-known
// owner of sprite j, and the walk stops there instead of re-walking the
// chain behind j (loadV1 uses this to stay linear).
//
// The walk is iterative and allocation-free: every step moves to a strictly
// smaller index (i-1 for a zero-length sprite, or a LinkedIndex already
// known to be < i), so it always terminates at an owner of pixel data, at
// sprite 0, or at an error, and needs no visited set to guard against a
// link cycle.
func v1PixelOwner(table *V1SpriteTable, i int, pixelOwners []int) (int, error) {
	for {
		if pixelOwners != nil && pixelOwners[i] >= 0 {
			return pixelOwners[i], nil
		}
		e := table.Sprites[i]
		if e.Length == 0 {
			if i == 0 {
				return 0, fmt.Errorf("sprite 0 has no pixel data of its own and no earlier sprite to inherit from")
			}
			i--
			continue
		}

		linked := e.LinkedIndex
		if linked >= i {
			linked = 0
		}
		if linked == 0 {
			return i, nil
		}
		if linked < 0 {
			return 0, fmt.Errorf("links to out-of-range sprite index %d", linked)
		}
		i = linked
	}
}

// decodeV1Pixels reads and decodes the PCX data owned by sprite i, which must
// be an owner returned by v1PixelOwner.
func decodeV1Pixels(table *V1SpriteTable, r io.ReaderAt, i int) (*PCXImage, error) {
	length, header, err := v1ImageData(table, r, i)
	if err != nil {
		return nil, err
	}
	if v1DeclaresNoRealImage(header) {
		return &PCXImage{Width: 1, Height: 1, BytesPerPixel: 1, Pixels: []byte{0}}, nil
	}
	data := make([]byte, length)
	if err := readFullAt(r, data, table.Sprites[i].Offset); err != nil {
		return nil, fmt.Errorf("reading pixel data: %w", err)
	}
	return DecodePCX(data)
}

// v1DeclaresNoRealImage reports a header whose size is unusable metadata,
// shown as one transparent pixel (see v1MaxPixelCount).
func v1DeclaresNoRealImage(header []byte) bool {
	w, h, ok := peekPCXDimensions(header)
	return ok && int64(w)*int64(h) >= v1MaxPixelCount
}

// v1ImageData returns the length of the PCX data owned by sprite i, its
// palette block left out, and the start of that data: its header, or all of
// it when shorter. The rest is not read, only checked to be in the file.
//
// A sprite that owns its palette (SharedPalette == false) declares a Length
// that includes its trailing palette block (see ResolveV1Palette). Exception: a
// 3-plane PCX carries no palette block, its stream fills the whole declared
// Length (.vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md).
func v1ImageData(table *V1SpriteTable, r io.ReaderAt, i int) (length int, header []byte, err error) {
	e := table.Sprites[i]
	if err := checkDataLength("v1 sprite", int(e.Length)); err != nil {
		return 0, nil, err
	}
	length = int(e.Length)
	err = readFullAt(r, make([]byte, 1), e.Offset+int64(length)-1)
	// The Length of a SharedPalette sprite can overstate what is left in the
	// file by exactly a palette block, seen on the last sprite of real files
	// (.vibe/decisions/017-v1-last-shared-palette-sprite-trailing-block.md).
	if errors.Is(err, io.EOF) && e.SharedPalette && length > V1PaletteBlockSize {
		length -= V1PaletteBlockSize
		err = readFullAt(r, make([]byte, 1), e.Offset+int64(length)-1)
	}
	if err != nil {
		return 0, nil, fmt.Errorf("reading pixel data: %w", err)
	}

	header = make([]byte, min(length, pcxHeaderSize))
	if err := readFullAt(r, header, e.Offset); err != nil {
		return 0, nil, fmt.Errorf("reading pixel data: %w", err)
	}
	if e.SharedPalette || isPCX3Plane(header) {
		return length, header, nil
	}
	if length < V1PaletteBlockSize {
		return 0, nil, fmt.Errorf("sprite %d: declared length %d is smaller than the %d-byte palette block it must contain", i, e.Length, V1PaletteBlockSize)
	}
	length -= V1PaletteBlockSize
	return length, header[:min(length, len(header))], nil
}

// readFullAt fills p from offset off; a reader may report io.EOF with the
// last bytes of its file, which is no error here.
func readFullAt(r io.ReaderAt, p []byte, off int64) error {
	n, err := r.ReadAt(p, off)
	if n == len(p) {
		return nil
	}
	return err
}

// loadV2 assembles a v2 .sff file's sprite table into SpriteGroups. Every
// field a Sprite needs is already present in a V2SpriteEntry, so no pixel
// data is decoded.
func loadV2(r io.ReaderAt) ([]SpriteGroup, error) {
	table, err := ParseV2(r)
	if err != nil {
		return nil, err
	}

	sprites := make([]Sprite, len(table.Sprites))
	for i, e := range table.Sprites {
		sprites[i] = Sprite{
			Group:   e.Group,
			Image:   e.Image,
			Width:   e.Width,
			Height:  e.Height,
			AxisX:   e.AxisX,
			AxisY:   e.AxisY,
			Palette: e.PaletteIndex,
		}
	}

	return groupSprites(sprites), nil
}

// groupSprites buckets sprites by Group into SpriteGroup values, preserving
// each sprite's relative order within its group, and returns the groups
// sorted by ascending group index.
func groupSprites(sprites []Sprite) []SpriteGroup {
	var order []int
	byGroup := make(map[int][]Sprite)
	for _, s := range sprites {
		if _, ok := byGroup[s.Group]; !ok {
			order = append(order, s.Group)
		}
		byGroup[s.Group] = append(byGroup[s.Group], s)
	}

	sort.Ints(order)
	groups := make([]SpriteGroup, len(order))
	for i, g := range order {
		groups[i] = SpriteGroup{Index: g, Sprites: byGroup[g]}
	}
	return groups
}
