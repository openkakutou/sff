package sff

// Tests for ResolveSpritePixels (backlog item 034): resolving one sprite's
// final on-screen RGBA pixels directly from a .sff file's raw bytes,
// combining what ParseV1/ParseV2, ResolveV1Pixels/DecodeV2Sprite, and
// ResolveV1Palette/ResolveV2Palette already do individually — needed so
// character-viewer-web can render real sprite images, not just metadata
// (earlier work only exposed sprite metadata; this function's own batched,
// stateless contract is decision
// .vibe/decisions/013-wasm-sprite-pixel-resolution-batched-stateless-contract.md).
// Reuses the same real fixtures and expected reference PNGs as the v1
// fixture-driven suite (item 028) so results are checked against ground
// truth, not just "didn't error".

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveSpritePixels_V1MatchesReferencePNG exercises the v1 path
// end-to-end against a real fixture, reusing v1-basic.sff and its expected
// output the same way TestV1Fixtures_DecodedPixelsMatchReferencePNGs does.
func TestResolveSpritePixels_V1MatchesReferencePNG(t *testing.T) {
	f := openTestdataFile(t, "v1-basic.sff")
	defer f.Close()

	table, err := ParseV1(f)
	if err != nil {
		t.Fatalf("ParseV1: %v", err)
	}
	target := table.Sprites[len(table.Sprites)-1]

	got, width, height, err := ResolveSpritePixels(f, target.Group, target.Image, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}

	want := decodeExpectedPNG(t, "v1-sprite-001.png")
	assertPixelsMatch(t, got, width, height, want)
}

// TestResolveSpritePixels_V1WithExternalPaletteOverride mirrors the
// "ExternalPalette" v1 fixture scenario: supplying an override must
// actually change the resolved colors to the override's, not the sprite's
// own.
func TestResolveSpritePixels_V1WithExternalPaletteOverride(t *testing.T) {
	f := openTestdataFile(t, "v1-external-palette-source.sff")
	defer f.Close()

	table, err := ParseV1(f)
	if err != nil {
		t.Fatalf("ParseV1: %v", err)
	}
	target := table.Sprites[len(table.Sprites)-1]

	actData, err := os.ReadFile(filepath.Join("testdata", "files", "cyclops-v1-palette1.act"))
	if err != nil {
		t.Fatalf("reading external palette: %v", err)
	}
	override, err := DecodeExternalPalette(actData)
	if err != nil {
		t.Fatalf("DecodeExternalPalette: %v", err)
	}

	got, width, height, err := ResolveSpritePixels(f, target.Group, target.Image, &override)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}

	want := decodeExpectedPNG(t, "v1-sprite-007.png")
	assertPixelsMatch(t, got, width, height, want)
}

// TestResolveSpritePixels_V2IndexedMatchesReferencePNG exercises the v2
// path for an indexed (palette-based) sprite against a real fixture.
func TestResolveSpritePixels_V2IndexedMatchesReferencePNG(t *testing.T) {
	cases := []struct {
		name string
		sff  string
		png  string
	}{
		{"RLE8", "v2-empty-palette-use-first.sff", "v2-sprite-009.png"},
		{"LZ5", "v2-lz5.sff", "v2-sprite-002.png"},
		{"PNG8", "v2-png8.sff", "v2-sprite-003.png"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := openTestdataFile(t, c.sff)
			defer f.Close()

			table, err := ParseV2(f)
			if err != nil {
				t.Fatalf("ParseV2: %v", err)
			}
			target := table.Sprites[len(table.Sprites)-1]

			got, width, height, err := ResolveSpritePixels(f, target.Group, target.Image, nil)
			if err != nil {
				t.Fatalf("ResolveSpritePixels: %v", err)
			}

			want := decodeExpectedPNG(t, c.png)
			assertPixelsMatch(t, got, width, height, want)
		})
	}
}

// TestResolveSpritePixels_V2DirectColorMatchesReferencePNG exercises the v2
// path for a direct-color (PNG24/32, no palette) sprite.
func TestResolveSpritePixels_V2DirectColorMatchesReferencePNG(t *testing.T) {
	cases := []struct {
		name string
		sff  string
		png  string
	}{
		{"PNG24", "v2-png24.sff", "v2-sprite-004.png"},
		{"PNG32", "v2-png32.sff", "v2-sprite-005.png"}, // straight alpha, compared by assertPixelsMatch
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := openTestdataFile(t, c.sff)
			defer f.Close()

			table, err := ParseV2(f)
			if err != nil {
				t.Fatalf("ParseV2: %v", err)
			}
			target := table.Sprites[len(table.Sprites)-1]

			got, width, height, err := ResolveSpritePixels(f, target.Group, target.Image, nil)
			if err != nil {
				t.Fatalf("ResolveSpritePixels: %v", err)
			}

			want := decodeExpectedPNG(t, c.png)
			assertPixelsMatch(t, got, width, height, want)
		})
	}
}

// TestResolveSpritePixels_SpriteNotFound asserts the "not found" error is
// distinguishable (a stable "sprite not found: " prefix, per
// .vibe/decisions/013-wasm-sprite-pixel-resolution-batched-stateless-contract.md)
// from every other kind of failure, so a caller probing candidate (group,
// image) pairs can tell "doesn't exist" apart from "something is broken".
func TestResolveSpritePixels_SpriteNotFound(t *testing.T) {
	f := openTestdataFile(t, "v1-basic.sff")
	defer f.Close()

	_, _, _, err := ResolveSpritePixels(f, 999999, 999999, nil)
	if err == nil {
		t.Fatal("expected an error for a nonexistent sprite, got nil")
	}
	const wantPrefix = "sprite not found: "
	if len(err.Error()) < len(wantPrefix) || err.Error()[:len(wantPrefix)] != wantPrefix {
		t.Errorf("error %q does not start with %q", err.Error(), wantPrefix)
	}
}

// TestResolveSpritePixels_MalformedFile asserts malformed/truncated input
// reports a descriptive error rather than panicking.
func TestResolveSpritePixels_MalformedFile(t *testing.T) {
	r := bytes.NewReader([]byte("not a real sff file"))

	_, _, _, err := ResolveSpritePixels(r, 0, 0, nil)
	if err == nil {
		t.Fatal("expected an error for a malformed file, got nil")
	}
}

// linkedV2Palettes are two banks of three colors each, hand-picked so a pixel
// drawn with the wrong bank cannot be mistaken for the right one.
func linkedV2Palettes() []V2WritePalette {
	bank0 := []byte{10, 20, 30, 255, 40, 50, 60, 255, 70, 80, 90, 255}
	bank1 := []byte{110, 120, 130, 255, 140, 150, 160, 255, 170, 180, 190, 255}
	return []V2WritePalette{
		{Group: 1, Number: 1, ColorCount: 3, ColorData: bank0},
		{Group: 1, Number: 2, ColorCount: 3, ColorData: bank1},
	}
}

// serializeLinkedV2 writes sprites and the two banks above as a v2.1 sheet.
func serializeLinkedV2(t *testing.T, sprites []V2WriteSprite) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, linkedV2Palettes()); err != nil {
		t.Fatalf("SerializeV2: %v", err)
	}
	return bytes.NewReader(buf.Bytes())
}

// linkedV2Owner is a 3x1 8-bit sprite (indices 2, 0, 1) drawn with bank 0.
func linkedV2Owner() V2WriteSprite {
	return V2WriteSprite{Group: 0, Image: 0, Width: 3, Height: 1, AxisX: 1, AxisY: 2, Format: V2FormatRaw, ColorDepth: 8, PixelData: []byte{2, 0, 1}}
}

func TestResolveSpritePixels_V2LinkedSprite_DrawsOwnersPixelsWithItsOwnPalette(t *testing.T) {
	// The linked sprite declares a different size (1x1) than its owner (3x1):
	// Ikemen GO gives it the owner's size (image.go shareCopy, commit 54d4148a).
	linked := V2WriteSprite{Group: 0, Image: 1, Width: 1, Height: 1, AxisX: 9, AxisY: 9, Format: V2FormatRaw, ColorDepth: 8, PaletteIndex: 1, LinkedIndex: 0}
	r := serializeLinkedV2(t, []V2WriteSprite{linkedV2Owner(), linked})

	got, width, height, err := ResolveSpritePixels(r, 0, 1, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	if width != 3 || height != 1 {
		t.Errorf("size = %dx%d, want the owner's 3x1", width, height)
	}
	want := []color.RGBA{{R: 170, G: 180, B: 190, A: 255}, {R: 110, G: 120, B: 130, A: 255}, {R: 140, G: 150, B: 160, A: 255}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("pixel %d: got %v, want %v (bank 1)", i, got[i], w)
		}
	}
}

func TestResolveSpritePixels_V2LinkedSprite_SharingThePaletteGivesTheOwnersPixels(t *testing.T) {
	linked := V2WriteSprite{Group: 0, Image: 1, Width: 3, Height: 1, Format: V2FormatRaw, ColorDepth: 8, PaletteIndex: 0, LinkedIndex: 0}
	r := serializeLinkedV2(t, []V2WriteSprite{linkedV2Owner(), linked})

	got, _, _, err := ResolveSpritePixels(r, 0, 1, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	want := []color.RGBA{{R: 70, G: 80, B: 90, A: 255}, {R: 10, G: 20, B: 30, A: 255}, {R: 40, G: 50, B: 60, A: 255}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("pixel %d: got %v, want %v (bank 0)", i, got[i], w)
		}
	}
}

func TestResolveSpritePixels_V2LinkedSprite_FollowsAChainOfLinks(t *testing.T) {
	first := V2WriteSprite{Group: 0, Image: 1, PaletteIndex: 0, LinkedIndex: 0}
	second := V2WriteSprite{Group: 0, Image: 2, PaletteIndex: 1, LinkedIndex: 1}
	r := serializeLinkedV2(t, []V2WriteSprite{linkedV2Owner(), first, second})

	got, width, height, err := ResolveSpritePixels(r, 0, 2, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	if width != 3 || height != 1 {
		t.Errorf("size = %dx%d, want the owner's 3x1", width, height)
	}
	if want := (color.RGBA{R: 170, G: 180, B: 190, A: 255}); got[0] != want {
		t.Errorf("pixel 0: got %v, want %v (bank 1)", got[0], want)
	}
}

func TestResolveSpritePixels_V2LinkedSprite_OverrideReplacesItsPalette(t *testing.T) {
	linked := V2WriteSprite{Group: 0, Image: 1, PaletteIndex: 1, LinkedIndex: 0}
	r := serializeLinkedV2(t, []V2WriteSprite{linkedV2Owner(), linked})
	var override Palette
	override[0] = color.RGBA{R: 1, G: 2, B: 3, A: 255}
	override[1] = color.RGBA{R: 4, G: 5, B: 6, A: 255}
	override[2] = color.RGBA{R: 7, G: 8, B: 9, A: 255}

	got, _, _, err := ResolveSpritePixels(r, 0, 1, &override)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	if want := (color.RGBA{R: 7, G: 8, B: 9, A: 255}); got[0] != want {
		t.Errorf("pixel 0: got %v, want %v (override)", got[0], want)
	}
}

func TestResolveSpritePixels_V2LinkedTrueColorSprite_DrawsOwnersPixels(t *testing.T) {
	img := &V2Image{Width: 2, Height: 1, BytesPerPixel: 4, Pixels: []byte{200, 100, 50, 255, 10, 20, 30, 128}}
	encoded, err := EncodeV2Sprite(V2FormatPNG32, img)
	if err != nil {
		t.Fatalf("EncodeV2Sprite: %v", err)
	}
	owner := V2WriteSprite{Group: 0, Image: 0, Width: 2, Height: 1, Format: V2FormatPNG32, ColorDepth: 32, PixelData: encoded}
	linked := V2WriteSprite{Group: 0, Image: 1, Width: 1, Height: 1, Format: V2FormatPNG32, ColorDepth: 32, PaletteIndex: 1, LinkedIndex: 0}
	r := serializeLinkedV2(t, []V2WriteSprite{owner, linked})

	got, width, height, err := ResolveSpritePixels(r, 0, 1, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	if width != 2 || height != 1 {
		t.Errorf("size = %dx%d, want the owner's 2x1", width, height)
	}
	want := []color.RGBA{{R: 200, G: 100, B: 50, A: 255}, {R: 10, G: 20, B: 30, A: 128}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("pixel %d: got %v, want %v", i, got[i], w)
		}
	}
}

func TestResolveSpritePixels_V2LinkedSprite_ALinkThatGoesNowhereIsAnError(t *testing.T) {
	// SerializeV2 refuses such links, so each case patches the link field of
	// sprite 1 (offset 12 of its 28-byte entry) after serializing a valid
	// sheet of three sprites: an owner, then two sprites linked to the one
	// before.
	cases := []struct {
		name  string
		link  uint16
		image int
	}{
		{"to itself", 1, 1},
		{"to a later sprite", 2, 1},
		{"past the end of the table", 7, 1},
		{"through a sprite whose own link goes nowhere", 1, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sprites := []V2WriteSprite{
				linkedV2Owner(),
				{Group: 0, Image: 1, LinkedIndex: 0},
				{Group: 0, Image: 2, LinkedIndex: 1},
			}
			r := serializeLinkedV2(t, sprites)
			data, err := io.ReadAll(io.NewSectionReader(r, 0, r.Size()))
			if err != nil {
				t.Fatal(err)
			}
			binary.LittleEndian.PutUint16(data[v2HeaderSize+v2SpriteEntrySize+12:], c.link)

			_, _, _, err = ResolveSpritePixels(bytes.NewReader(data), 0, c.image, nil)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if strings.HasPrefix(err.Error(), "sprite not found") {
				t.Errorf("a broken link must not read as a missing sprite: %v", err)
			}
			if strings.Contains(err.Error(), "not yet supported") {
				t.Errorf("a broken link must be reported as such: %v", err)
			}
		})
	}
}

// TestCheckSpriteDimensions guards ResolveSpritePixels against a corrupt or
// adversarial file declaring an implausibly large sprite (this function is
// reachable directly from untrusted caller-supplied bytes via the WASM
// boundary — see
// .vibe/decisions/013-wasm-sprite-pixel-resolution-batched-stateless-contract.md).
// The bound is on total pixel *area* (width*height), not either axis
// independently — see
// .vibe/decisions/016-sprite-dimension-limit-is-area-based-not-per-axis.md:
// a real corpus scan (backlog item 007) found legitimate extreme-aspect-
// ratio "filmstrip" sprites (one axis far beyond SpritePixelDimensionLimit,
// total area well under it) that a per-axis check rejected outright, while
// the memory-safety guarantee this function exists for (bounding the pixel
// buffer ResolveSpritePixels allocates) only ever depended on area.
func TestCheckSpriteDimensions(t *testing.T) {
	cases := []struct {
		name          string
		width, height int
		wantErr       bool
	}{
		{"Zero", 0, 0, false},
		{"TypicalSprite", 200, 300, false},
		{"AtLimit", SpritePixelDimensionLimit, SpritePixelDimensionLimit, false},
		{"OneAxisOverLimitButAreaWithinBound", SpritePixelDimensionLimit + 1, 1, false},
		{"AreaJustOverLimit", SpritePixelDimensionLimit, SpritePixelDimensionLimit + 1, true},
		{"BothAxesHuge", SpritePixelDimensionLimit * 2, SpritePixelDimensionLimit * 2, true},
		// Real corpus sprites (backlog item 007), exact declared dimensions:
		// legitimate filmstrip-shaped sprites, not corrupt.
		{"RealCorpusSupergirlFilmstrip", 17637, 249, false},
		{"RealCorpusSatanZ2Filmstrip", 9979, 24, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkSpriteDimensions(c.width, c.height)
			if c.wantErr && err == nil {
				t.Errorf("checkSpriteDimensions(%d, %d): expected an error, got nil", c.width, c.height)
			}
			if !c.wantErr && err != nil {
				t.Errorf("checkSpriteDimensions(%d, %d): unexpected error: %v", c.width, c.height, err)
			}
		})
	}
}

func benchmarkResolveSpritePixels(b *testing.B, data []byte) {
	r := bytes.NewReader(data)
	group, image := largeSheetGroup(largeSheetBenchTarget), largeSheetImage(largeSheetBenchTarget)
	b.ReportAllocs()
	for b.Loop() {
		if _, _, _, err := ResolveSpritePixels(r, group, image, nil); err != nil {
			b.Fatalf("ResolveSpritePixels: %v", err)
		}
	}
}

func BenchmarkResolveSpritePixels_V1LargeSheet(b *testing.B) {
	benchmarkResolveSpritePixels(b, buildLargeV1Sheet(b))
}

func BenchmarkResolveSpritePixels_V2LargeSheet(b *testing.B) {
	benchmarkResolveSpritePixels(b, buildLargeV2Sheet(b))
}

// The v1-pcx-3plane.sff fixture is a real 3-plane (24-bit) sprite (Donkey
// Kong SD, group 2000 image 18, 52x52, magenta background) — see
// .vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md. Expected
// colors below were read once with a separate throwaway Python PCX decoder.

func resolve3PlaneFixture(t *testing.T, override *Palette) ([]color.RGBA, int, int) {
	t.Helper()
	f := openTestdataFile(t, "v1-pcx-3plane.sff")
	defer f.Close()
	got, w, h, err := ResolveSpritePixels(f, 2000, 18, override)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	return got, w, h
}

func TestResolveSpritePixels_ThreePlaneSprite_ReturnsRealColorsWithKeyColorTransparent(t *testing.T) {
	got, w, h := resolve3PlaneFixture(t, nil)
	if w != 52 || h != 52 || len(got) != 52*52 {
		t.Fatalf("got %dx%d with %d pixels, want 52x52 with %d", w, h, len(got), 52*52)
	}
	if got[0].A != 0 {
		t.Errorf("top-left pixel = %v, want fully transparent", got[0])
	}
	if want := (color.RGBA{192, 64, 136, 255}); got[0*52+21] != want {
		t.Errorf("pixel (21,0) = %v, want %v", got[0*52+21], want)
	}
	if want := (color.RGBA{232, 96, 200, 255}); got[36*52+4] != want {
		t.Errorf("pixel (4,36) = %v, want %v", got[36*52+4], want)
	}
	opaque := 0
	for _, p := range got {
		if p.A == 255 {
			opaque++
		}
	}
	if opaque != 196 {
		t.Errorf("opaque pixel count = %d, want 196", opaque)
	}
}

func TestResolveSpritePixels_ThreePlaneSprite_IgnoresOverridePalette(t *testing.T) {
	var override Palette
	for i := range override {
		override[i] = color.RGBA{1, 2, 3, 255}
	}
	want, _, _ := resolve3PlaneFixture(t, nil)
	got, _, _ := resolve3PlaneFixture(t, &override)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pixel %d = %v with override, want %v (override must have no effect)", i, got[i], want[i])
		}
	}
}

func TestResolveSpritePixels_ThreePlaneSpriteShorterThanPaletteBlock_ResolvesWithoutPaletteError(t *testing.T) {
	// 2x2, bytesPerLine 2: 128-byte header + 12 data bytes = 140 bytes,
	// well under the 768 bytes an indexed sprite's palette block needs.
	pcx := buildPCXHeader(1, 8, 0, 0, 1, 1, 3, 2)
	pcx = append(pcx, 10, 20, 30, 40, 50, 60)    // row 0: R(10,20) G(30,40) B(50,60)
	pcx = append(pcx, 70, 80, 90, 100, 110, 120) // row 1: R(70,80) G(90,100) B(110,120)
	data := buildV1File(t, 1, 1, false, []v1SubfileSpec{
		{length: uint32(len(pcx)), group: 2000, image: 20, pixelDataLen: len(pcx)},
	})
	copy(data[len(data)-len(pcx):], pcx)

	got, w, h, err := ResolveSpritePixels(bytes.NewReader(data), 2000, 20, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	if w != 2 || h != 2 {
		t.Fatalf("got %dx%d, want 2x2", w, h)
	}
	if want := (color.RGBA{20, 40, 60, 255}); got[1] != want {
		t.Errorf("pixel (1,0) = %v, want %v", got[1], want)
	}
	if want := (color.RGBA{80, 100, 120, 255}); got[3] != want {
		t.Errorf("pixel (1,1) = %v, want %v", got[3], want)
	}
}

func TestResolveSpritePixels_ZeroLengthSpriteLinkedToThreePlaneOwner_ReturnsOwnersPixelsAndLoadsSameSize(t *testing.T) {
	pcx := buildPCXHeader(1, 8, 0, 0, 1, 1, 3, 2)
	pcx = append(pcx, 10, 20, 30, 40, 50, 60)
	pcx = append(pcx, 70, 80, 90, 100, 110, 120)
	data := buildV1File(t, 1, 2, false, []v1SubfileSpec{
		{length: uint32(len(pcx)), group: 2000, image: 20, pixelDataLen: len(pcx)},
		{length: 0, group: 2000, image: 21, pixelDataLen: 0},
	})
	copy(data[headerSize+subheaderSize:], pcx) // sprite 0's pixel data

	owner, ow, oh, err := ResolveSpritePixels(bytes.NewReader(data), 2000, 20, nil)
	if err != nil {
		t.Fatalf("owner: %v", err)
	}
	got, w, h, err := ResolveSpritePixels(bytes.NewReader(data), 2000, 21, nil)
	if err != nil {
		t.Fatalf("linked: %v", err)
	}
	if w != 2 || h != 2 || ow != 2 || oh != 2 || len(got) != 4 {
		t.Fatalf("got %dx%d (%d px), owner %dx%d, want 2x2", w, h, len(got), ow, oh)
	}
	for i := range got {
		if got[i] != owner[i] {
			t.Fatalf("pixel %d = %v, owner has %v", i, got[i], owner[i])
		}
	}
	if want := (color.RGBA{80, 100, 120, 255}); got[3] != want {
		t.Errorf("pixel (1,1) = %v, want %v", got[3], want)
	}
	groups, err := Load(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(groups) != 1 || len(groups[0].Sprites) != 2 {
		t.Fatalf("got %d groups, want 1 with 2 sprites", len(groups))
	}
	if s := groups[0].Sprites[1]; s.Image != 21 || s.Width != 2 || s.Height != 2 {
		t.Errorf("linked sprite: image %d %dx%d, want image 21 2x2", s.Image, s.Width, s.Height)
	}
}

// v2HeaderVerlo2Offset is where the second version byte (verlo2) sits in the
// v2 header: the version bytes start at offset 12, after the signature.
const v2HeaderVerlo2Offset = 13

// buildIndexedV2File builds a one-sprite, one-palette .sff v2 file whose
// sprite is the 4x1 indices {0,1,2,3} encoded in format, over a palette
// whose stored alpha is 255, 0, 128, 255. verlo2 is the version byte that
// decides the palette alpha rule (0 = v2.0.0.0, 1 = v2.0.1.0).
func buildIndexedV2File(t *testing.T, verlo2 byte, format int) []byte {
	t.Helper()
	palette := []byte{10, 20, 30, 255, 40, 50, 60, 0, 70, 80, 90, 128, 1, 2, 3, 255}
	pixels := mustEncodeV2Sprite(t, format, &V2Image{Width: 4, Height: 1, BytesPerPixel: 1, Pixels: []byte{0, 1, 2, 3}})
	dataStart := uint32(v2HeaderSize + v2PaletteEntrySize + v2SpriteEntrySize)
	data := buildV2File(t, 2, 1, 1, 0, 0,
		[]v2PaletteSpec{{colorCount: 4, ofs: dataStart, length: uint32(len(palette))}},
		[]v2SpriteSpec{{width: 4, height: 1, format: byte(format), colorDepth: 8, ofs: dataStart + uint32(len(palette)), length: uint32(len(pixels))}},
	)
	data[v2HeaderVerlo2Offset] = verlo2
	data = append(data, palette...)
	return append(data, pixels...)
}

func TestResolveSpritePixels_V2IndexedFormats_UsePaletteAlphaLiterally(t *testing.T) {
	formats := map[string]int{"raw": V2FormatRaw, "PNG8": V2FormatPNG8, "RLE8": V2FormatRLE8, "RLE5": V2FormatRLE5, "LZ5": V2FormatLZ5}
	for name, format := range formats {
		t.Run(name, func(t *testing.T) {
			data := buildIndexedV2File(t, 1, format)

			got, _, _, err := ResolveSpritePixels(bytes.NewReader(data), 0, 0, nil)
			if err != nil {
				t.Fatalf("ResolveSpritePixels: %v", err)
			}
			want := []color.RGBA{{R: 10, G: 20, B: 30, A: 255}, {R: 40, G: 50, B: 60, A: 0}, {R: 70, G: 80, B: 90, A: 128}, {R: 1, G: 2, B: 3, A: 255}}
			for i, w := range want {
				if got[i] != w {
					t.Errorf("pixel %d: got %v, want %v", i, got[i], w)
				}
			}
		})
	}
}

func TestResolveSpritePixels_V2Version2000IndexedFormats_ForceIndexZeroTransparent(t *testing.T) {
	formats := map[string]int{"raw": V2FormatRaw, "PNG8": V2FormatPNG8, "RLE8": V2FormatRLE8, "RLE5": V2FormatRLE5, "LZ5": V2FormatLZ5}
	for name, format := range formats {
		t.Run(name, func(t *testing.T) {
			data := buildIndexedV2File(t, 0, format)

			got, _, _, err := ResolveSpritePixels(bytes.NewReader(data), 0, 0, nil)
			if err != nil {
				t.Fatalf("ResolveSpritePixels: %v", err)
			}
			want := []color.RGBA{{R: 10, G: 20, B: 30, A: 0}, {R: 40, G: 50, B: 60, A: 255}, {R: 70, G: 80, B: 90, A: 255}, {R: 1, G: 2, B: 3, A: 255}}
			for i, w := range want {
				if got[i] != w {
					t.Errorf("pixel %d: got %v, want %v", i, got[i], w)
				}
			}
		})
	}
}

func TestResolveSpritePixels_V2PNG32Fixture_KeepsStraightAlphaOfSemiTransparentPixels(t *testing.T) {
	f := openTestdataFile(t, "v2-png32.sff")
	defer f.Close()
	table, err := ParseV2(f)
	if err != nil {
		t.Fatalf("ParseV2: %v", err)
	}
	target := table.Sprites[len(table.Sprites)-1]

	got, _, _, err := ResolveSpritePixels(f, target.Group, target.Image, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	semiTransparent := 0
	for _, c := range got {
		if c.A > 0 && c.A < 255 {
			semiTransparent++
		}
	}
	if semiTransparent == 0 {
		t.Fatal("fixture has no semi-transparent pixel to check")
	}
	want := decodeExpectedPNG(t, "v2-sprite-005.png")
	assertPixelsMatch(t, got, target.Width, target.Height, want)
}

func TestResolveSpritePixels_V2PNG24WithAlpha_KeepsStraightAlpha(t *testing.T) {
	pixels := buildPNG32(t, 3, 1, pngWithAlphaRGBA)
	dataStart := uint32(v2HeaderSize + v2SpriteEntrySize)
	data := buildV2File(t, 2, 1, 0, 0, 0, nil,
		[]v2SpriteSpec{{width: 3, height: 1, format: V2FormatPNG24, colorDepth: 24, ofs: dataStart, length: uint32(len(pixels))}},
	)
	data = append(data, pixels...)

	got, _, _, err := ResolveSpritePixels(bytes.NewReader(data), 0, 0, nil)
	if err != nil {
		t.Fatalf("ResolveSpritePixels: %v", err)
	}
	want := []color.RGBA{{R: 0, G: 255, B: 0, A: 255}, {R: 200, G: 100, B: 50, A: 128}, {R: 10, G: 20, B: 30, A: 0}}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("pixel %d: got %v, want %v", i, got[i], w)
		}
	}
}
