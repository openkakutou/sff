package sff

import (
	"bytes"
	"image/color"
	"reflect"
	"strings"
	"testing"
)

// mustEncodeV2Sprite is a test helper wrapping EncodeV2Sprite for building
// fixture pixel data; it fails the test immediately on error since these
// fixtures are always valid.
func mustEncodeV2Sprite(t *testing.T, format int, img *V2Image) []byte {
	t.Helper()
	data, err := EncodeV2Sprite(format, img)
	if err != nil {
		t.Fatalf("test setup: EncodeV2Sprite failed: %v", err)
	}
	return data
}

func TestSerializeV2_MultiSpriteRoundTrip_ReparsesToEquivalentMetadataAndPixels(t *testing.T) {
	rawImg := &V2Image{Width: 3, Height: 2, BytesPerPixel: 1, Pixels: []byte{1, 2, 3, 4, 5, 6}}
	png8Img := &V2Image{Width: 2, Height: 2, BytesPerPixel: 1, Pixels: []byte{9, 8, 7, 6}}
	png24Img := &V2Image{Width: 2, Height: 1, BytesPerPixel: 3, Pixels: []byte{255, 0, 0, 0, 255, 0}}
	png32Img := &V2Image{Width: 1, Height: 1, BytesPerPixel: 4, Pixels: []byte{200, 100, 50, 128}}

	sprites := []V2WriteSprite{
		{
			Group: 0, Image: 0, Width: 3, Height: 2, AxisX: 1, AxisY: -1,
			Format: V2FormatRaw, ColorDepth: 8, PaletteIndex: 0,
			PixelData: mustEncodeV2Sprite(t, V2FormatRaw, rawImg),
		},
		{
			Group: 0, Image: 1, Width: 2, Height: 2, AxisX: 0, AxisY: 0,
			Format: V2FormatPNG8, ColorDepth: 8, PaletteIndex: 0,
			PixelData: mustEncodeV2Sprite(t, V2FormatPNG8, png8Img),
		},
		{
			Group: 1, Image: 0, Width: 2, Height: 1, AxisX: 2, AxisY: 3,
			Format: V2FormatPNG24, ColorDepth: 24, PaletteIndex: -1,
			PixelData: mustEncodeV2Sprite(t, V2FormatPNG24, png24Img),
		},
		{
			Group: 1, Image: 1, Width: 1, Height: 1, AxisX: 0, AxisY: 0,
			Format: V2FormatPNG32, ColorDepth: 32, PaletteIndex: -1,
			PixelData: mustEncodeV2Sprite(t, V2FormatPNG32, png32Img),
		},
	}

	palettes := []V2WritePalette{
		{Group: 0, Number: 0, ColorCount: 2, ColorData: []byte{255, 0, 0, 255, 0, 255, 0, 255}},
	}

	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, palettes); err != nil {
		t.Fatalf("SerializeV2 returned error: %v", err)
	}

	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}

	if table.Header.Version != [4]byte{0, 1, 0, 2} {
		t.Errorf("expected version {0,1,0,2}, got %v", table.Header.Version)
	}
	if len(table.Sprites) != 4 {
		t.Fatalf("expected 4 sprites, got %d", len(table.Sprites))
	}
	if len(table.Palettes) != 1 {
		t.Fatalf("expected 1 palette, got %d", len(table.Palettes))
	}

	wantImages := []*V2Image{rawImg, png8Img, png24Img, png32Img}
	wantFormats := []int{V2FormatRaw, V2FormatPNG8, V2FormatPNG24, V2FormatPNG32}
	for i, want := range wantImages {
		entry := table.Sprites[i]
		raw := make([]byte, entry.Length)
		if _, err := bytes.NewReader(buf.Bytes()).ReadAt(raw, entry.Offset); err != nil {
			t.Fatalf("sprite %d: reading pixel data at offset %d: %v", i, entry.Offset, err)
		}
		decoded, err := DecodeV2Sprite(entry.Format, entry.Width, entry.Height, entry.ColorDepth, raw)
		if err != nil {
			t.Fatalf("sprite %d: DecodeV2Sprite: %v", i, err)
		}
		if entry.Format != wantFormats[i] {
			t.Errorf("sprite %d: expected format %d, got %d", i, wantFormats[i], entry.Format)
		}
		if !bytesEqual(decoded.Pixels, want.Pixels) {
			t.Errorf("sprite %d: expected pixels %v, got %v", i, want.Pixels, decoded.Pixels)
		}
	}

	// Palette bank reference preserved: sprite 0/1 point at palette (0,0).
	if table.Sprites[0].PaletteIndex != 0 || table.Sprites[1].PaletteIndex != 0 {
		t.Errorf("expected sprites 0 and 1 to reference palette index 0, got %d and %d", table.Sprites[0].PaletteIndex, table.Sprites[1].PaletteIndex)
	}

	paletteEntry := table.Palettes[0]
	if paletteEntry.Group != 0 || paletteEntry.Number != 0 || paletteEntry.ColorCount != 2 {
		t.Errorf("unexpected palette metadata: %+v", paletteEntry)
	}
	colorData := make([]byte, paletteEntry.Length)
	if _, err := bytes.NewReader(buf.Bytes()).ReadAt(colorData, paletteEntry.Offset); err != nil {
		t.Fatalf("reading palette color data at offset %d: %v", paletteEntry.Offset, err)
	}
	if !bytesEqual(colorData, palettes[0].ColorData) {
		t.Errorf("expected palette color data %v, got %v", palettes[0].ColorData, colorData)
	}
}

func TestSerializeV2_ZeroSpritesAndPalettes_ProducesFileThatReparsesEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, nil, nil); err != nil {
		t.Fatalf("SerializeV2 returned error: %v", err)
	}

	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}
	if len(table.Sprites) != 0 {
		t.Errorf("expected 0 sprites, got %d", len(table.Sprites))
	}
	if len(table.Palettes) != 0 {
		t.Errorf("expected 0 palettes, got %d", len(table.Palettes))
	}
}

func TestSerializeV2_LinkedSprite_PreservesLinkageAndTargetPixelsSurviveRoundTrip(t *testing.T) {
	targetImg := &V2Image{Width: 2, Height: 2, BytesPerPixel: 1, Pixels: []byte{1, 2, 3, 4}}

	sprites := []V2WriteSprite{
		{
			Group: 0, Image: 0, Width: 2, Height: 2, Format: V2FormatRaw, ColorDepth: 8,
			PixelData: mustEncodeV2Sprite(t, V2FormatRaw, targetImg),
		},
		{Group: 0, Image: 1, Width: 2, Height: 2, LinkedIndex: 0}, // links to sprite 0, no PixelData
	}

	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, nil); err != nil {
		t.Fatalf("SerializeV2 returned error: %v", err)
	}

	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}

	linked := table.Sprites[1]
	if linked.Length != 0 {
		t.Errorf("expected linked sprite Length 0, got %d", linked.Length)
	}
	if linked.LinkedIndex != 0 {
		t.Errorf("expected linked sprite LinkedIndex 0, got %d", linked.LinkedIndex)
	}

	target := table.Sprites[linked.LinkedIndex]
	raw := make([]byte, target.Length)
	if _, err := bytes.NewReader(buf.Bytes()).ReadAt(raw, target.Offset); err != nil {
		t.Fatalf("reading linked target pixel data: %v", err)
	}
	decoded, err := DecodeV2Sprite(target.Format, target.Width, target.Height, target.ColorDepth, raw)
	if err != nil {
		t.Fatalf("DecodeV2Sprite on linked target: %v", err)
	}
	if !bytesEqual(decoded.Pixels, targetImg.Pixels) {
		t.Errorf("expected linked target pixels %v, got %v", targetImg.Pixels, decoded.Pixels)
	}
}

func TestSerializeV2_LinkedPalette_PreservesLinkageAndTargetColorDataSurvives(t *testing.T) {
	targetColors := []byte{1, 2, 3, 4, 5, 6, 7, 8}

	palettes := []V2WritePalette{
		{Group: 0, Number: 0, ColorCount: 2, ColorData: targetColors},
		{Group: 0, Number: 1, ColorCount: 2, LinkedIndex: 0}, // links to palette 0, no ColorData
	}

	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, nil, palettes); err != nil {
		t.Fatalf("SerializeV2 returned error: %v", err)
	}

	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}

	linked := table.Palettes[1]
	if linked.Length != 0 {
		t.Errorf("expected linked palette Length 0, got %d", linked.Length)
	}
	if linked.LinkedIndex != 0 {
		t.Errorf("expected linked palette LinkedIndex 0, got %d", linked.LinkedIndex)
	}

	target := table.Palettes[linked.LinkedIndex]
	raw := make([]byte, target.Length)
	if _, err := bytes.NewReader(buf.Bytes()).ReadAt(raw, target.Offset); err != nil {
		t.Fatalf("reading linked target color data: %v", err)
	}
	if !bytesEqual(raw, targetColors) {
		t.Errorf("expected linked target color data %v, got %v", targetColors, raw)
	}
}

func TestSerializeV2_LinkedIndexOutOfBounds_ReturnsError(t *testing.T) {
	sprites := []V2WriteSprite{
		{Group: 0, Image: 0, Width: 1, Height: 1, Format: V2FormatRaw, ColorDepth: 8, PixelData: []byte{1}},
		{Group: 0, Image: 1, LinkedIndex: 7}, // no sprite at index 7
	}

	var buf bytes.Buffer
	err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, nil)
	if err == nil {
		t.Fatal("expected an error for an out-of-bounds sprite LinkedIndex, got nil")
	}
}

func TestSerializeV2_SelfReferencingLinkedIndex_ReturnsError(t *testing.T) {
	sprites := []V2WriteSprite{
		{Group: 0, Image: 0, LinkedIndex: 0}, // links to itself, no PixelData anywhere
	}

	var buf bytes.Buffer
	err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, nil)
	if err == nil {
		t.Fatal("expected an error for a self-referencing sprite LinkedIndex, got nil")
	}
}

func TestSerializeV2_PaletteLinkedIndexOutOfBounds_ReturnsError(t *testing.T) {
	palettes := []V2WritePalette{
		{Group: 0, Number: 0, LinkedIndex: 3}, // no palette at index 3
	}

	var buf bytes.Buffer
	err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, nil, palettes)
	if err == nil {
		t.Fatal("expected an error for an out-of-bounds palette LinkedIndex, got nil")
	}
}

func TestSerializeV2_WriterError_IsPropagated(t *testing.T) {
	sprites := []V2WriteSprite{
		{Group: 0, Image: 0, Width: 1, Height: 1, Format: V2FormatRaw, ColorDepth: 8, PixelData: []byte{1}},
	}

	err := SerializeV2(failingWriter{}, [4]byte{0, 1, 0, 2}, sprites, nil)
	if err == nil {
		t.Fatal("expected the writer's error to be propagated, got nil")
	}
}

// v2Resolved is what a reader gives for one sprite: its pixels and size from
// ResolveSpritePixels, its axis and palette bank from Load.
type v2Resolved struct {
	pixels        []color.RGBA
	width, height int
	axisX, axisY  int
}

// resolveAllV2 serializes the sheet and reads every sprite back through Load
// and ResolveSpritePixels, which follow a link as Ikemen GO does. It fails the
// test when any sprite does not resolve.
func resolveAllV2(t *testing.T, sprites []V2WriteSprite, palettes []V2WritePalette) map[[2]int]v2Resolved {
	t.Helper()
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, palettes); err != nil {
		t.Fatalf("SerializeV2: %v", err)
	}
	r := bytes.NewReader(buf.Bytes())
	groups, err := Load(r)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	out := map[[2]int]v2Resolved{}
	for _, g := range groups {
		for _, s := range g.Sprites {
			px, w, h, err := ResolveSpritePixels(r, s.Group, s.Image, nil)
			if err != nil {
				t.Fatalf("ResolveSpritePixels(%d, %d): %v", s.Group, s.Image, err)
			}
			out[[2]int{s.Group, s.Image}] = v2Resolved{px, w, h, s.AxisX, s.AxisY}
		}
	}
	return out
}

// bank0 and bank1 colors of linkedV2Palettes, for indices 0, 1, 2.
var (
	v2Bank0 = []color.RGBA{{R: 10, G: 20, B: 30, A: 255}, {R: 40, G: 50, B: 60, A: 255}, {R: 70, G: 80, B: 90, A: 255}}
	v2Bank1 = []color.RGBA{{R: 110, G: 120, B: 130, A: 255}, {R: 140, G: 150, B: 160, A: 255}, {R: 170, G: 180, B: 190, A: 255}}
)

func colorsOf(bank []color.RGBA, indices ...int) []color.RGBA {
	out := make([]color.RGBA, len(indices))
	for i, n := range indices {
		out[i] = bank[n]
	}
	return out
}

func v2RawOwner(group, image int, indices ...byte) V2WriteSprite {
	return V2WriteSprite{Group: group, Image: image, Width: len(indices), Height: 1, Format: V2FormatRaw, ColorDepth: 8, PixelData: indices}
}

func TestSerializeV2_LinkToALaterSprite_IsWrittenAsACopyThatReadsBack(t *testing.T) {
	linked := V2WriteSprite{Group: 0, Image: 0, Width: 1, Height: 1, AxisX: 5, AxisY: 6, Format: V2FormatRaw, ColorDepth: 8, PaletteIndex: 1, LinkedIndex: 1}
	sprites := []V2WriteSprite{linked, v2RawOwner(0, 1, 2, 0, 1)}

	got := resolveAllV2(t, sprites, linkedV2Palettes())

	want := v2Resolved{pixels: colorsOf(v2Bank1, 2, 0, 1), width: 3, height: 1, axisX: 5, axisY: 6}
	if !reflect.DeepEqual(got[[2]int{0, 0}], want) {
		t.Errorf("linked sprite = %+v, want the owner's pixels and size with its own axis and bank 1: %+v", got[[2]int{0, 0}], want)
	}
	if sprites[0].LinkedIndex != 1 || len(sprites[0].PixelData) != 0 {
		t.Errorf("SerializeV2 modified its input: %+v", sprites[0])
	}
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, linkedV2Palettes()); err != nil {
		t.Fatal(err)
	}
	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if table.Sprites[0].Length == 0 {
		t.Error("the link to a later sprite was written as a link, which Ikemen GO draws as nothing")
	}
}

func TestSerializeV2_LinkToAnEarlierSprite_IsWrittenAsALink(t *testing.T) {
	sprites := []V2WriteSprite{v2RawOwner(0, 0, 1, 2), {Group: 0, Image: 1, Width: 2, Height: 1, PaletteIndex: 1, LinkedIndex: 0}}
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, linkedV2Palettes()); err != nil {
		t.Fatal(err)
	}
	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if table.Sprites[1].Length != 0 || table.Sprites[1].LinkedIndex != 0 {
		t.Errorf("sprite 1 = %+v, want a zero-length link to sprite 0", table.Sprites[1])
	}
}

func TestSerializeV2_LinkToAnEarlierSpriteThatLinksForward_ReadsBackTheOwnersPixels(t *testing.T) {
	sprites := []V2WriteSprite{
		v2RawOwner(0, 0, 0),
		{Group: 0, Image: 1, Width: 1, Height: 1, LinkedIndex: 2},
		v2RawOwner(0, 2, 2, 1),
		{Group: 0, Image: 3, Width: 1, Height: 1, PaletteIndex: 1, LinkedIndex: 1},
	}

	got := resolveAllV2(t, sprites, linkedV2Palettes())

	if want := colorsOf(v2Bank1, 2, 1); !reflect.DeepEqual(got[[2]int{0, 3}].pixels, want) {
		t.Errorf("sprite 3 = %v, want %v", got[[2]int{0, 3}].pixels, want)
	}
	if want := colorsOf(v2Bank0, 2, 1); !reflect.DeepEqual(got[[2]int{0, 1}].pixels, want) {
		t.Errorf("sprite 1 = %v, want %v", got[[2]int{0, 1}].pixels, want)
	}
}

func TestSerializeV2_LinkThatGoesNowhere_IsRefused(t *testing.T) {
	cases := map[string][]V2WriteSprite{
		"out of range":   {v2RawOwner(0, 0, 1), {Group: 0, Image: 1, LinkedIndex: 5}},
		"to itself":      {v2RawOwner(0, 0, 1), {Group: 0, Image: 1, LinkedIndex: 1}},
		"in a loop":      {{Group: 0, Image: 0, LinkedIndex: 1}, {Group: 0, Image: 1, LinkedIndex: 0}},
		"into a loop":    {{Group: 0, Image: 0, LinkedIndex: 1}, {Group: 0, Image: 1, LinkedIndex: 0}, {Group: 0, Image: 2, LinkedIndex: 0}},
		"negative index": {v2RawOwner(0, 0, 1), {Group: 0, Image: 1, LinkedIndex: -1}},
		"a long loop":    {{Group: 0, Image: 0, LinkedIndex: 2}, v2RawOwner(0, 1, 1), {Group: 0, Image: 2, LinkedIndex: 3}, {Group: 0, Image: 3, LinkedIndex: 0}},
	}
	for name, sprites := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, linkedV2Palettes())
			if err == nil || !strings.HasPrefix(err.Error(), "sff: v2: ") {
				t.Fatalf("err = %v, want an \"sff: v2: \" error", err)
			}
		})
	}
}

func TestSerializeV2_PaletteLinkedToALaterBank_IsWrittenAsACopyThatReadsBack(t *testing.T) {
	banks := linkedV2Palettes()
	palettes := []V2WritePalette{{Group: 1, Number: 1, ColorCount: 3, LinkedIndex: 1}, banks[1]}
	sprites := []V2WriteSprite{v2RawOwner(0, 0, 2, 0)}

	got := resolveAllV2(t, sprites, palettes)

	if want := colorsOf(v2Bank1, 2, 0); !reflect.DeepEqual(got[[2]int{0, 0}].pixels, want) {
		t.Errorf("pixels = %v, want bank 1's colors %v", got[[2]int{0, 0}].pixels, want)
	}
	if palettes[0].LinkedIndex != 1 || len(palettes[0].ColorData) != 0 {
		t.Errorf("SerializeV2 modified its input: %+v", palettes[0])
	}
	var buf bytes.Buffer
	if err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, sprites, palettes); err != nil {
		t.Fatal(err)
	}
	table, err := ParseV2(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if table.Palettes[0].Length == 0 {
		t.Error("the link to a later bank was written as a link, which Ikemen GO reads as its first palette")
	}
}

func TestSerializeV2_PaletteLinkThatGoesNowhere_IsRefused(t *testing.T) {
	banks := linkedV2Palettes()
	cases := map[string][]V2WritePalette{
		"out of range": {banks[0], {Group: 1, Number: 2, LinkedIndex: 9}},
		"to itself":    {banks[0], {Group: 1, Number: 2, LinkedIndex: 1}},
		"in a loop":    {{Group: 1, Number: 1, LinkedIndex: 1}, {Group: 1, Number: 2, LinkedIndex: 0}},
	}
	for name, palettes := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			err := SerializeV2(&buf, [4]byte{0, 1, 0, 2}, []V2WriteSprite{v2RawOwner(0, 0, 1)}, palettes)
			if err == nil || !strings.HasPrefix(err.Error(), "sff: v2: ") {
				t.Fatalf("err = %v, want an \"sff: v2: \" error", err)
			}
		})
	}
}
