package sff

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// mustEncodePCX is a test helper wrapping EncodePCX for building fixture
// pixel data; it fails the test immediately on error since these fixtures
// are always valid.
func mustEncodePCX(t *testing.T, img *PCXImage) []byte {
	t.Helper()
	data, err := EncodePCX(img)
	if err != nil {
		t.Fatalf("test setup: EncodePCX failed: %v", err)
	}
	return data
}

// v1TestPalette returns a valid V1PaletteBlockSize-byte block for a
// V1WriteSprite that does not share its palette — its exact colors are
// irrelevant to these serializer tests, only its size.
func v1TestPalette() []byte {
	return make([]byte, V1PaletteBlockSize)
}

func TestSerializeV1_MultiSpriteRoundTrip_ReparsesToEquivalentMetadataAndPixels(t *testing.T) {
	spriteAPixels := &PCXImage{Width: 4, Height: 2, Pixels: []byte{1, 1, 1, 2, 5, 6, 7, 8}}
	spriteBPixels := &PCXImage{Width: 2, Height: 3, Pixels: []byte{9, 9, 8, 8, 7, 7}}

	sprites := []V1WriteSprite{
		{
			Group: 0, Image: 0, AxisX: 5, AxisY: -3, SharedPalette: false,
			PixelData: mustEncodePCX(t, spriteAPixels), Palette: v1TestPalette(),
		},
		{
			Group: 0, Image: 1, AxisX: 1, AxisY: 2, SharedPalette: true,
			PixelData: mustEncodePCX(t, spriteBPixels),
		},
		{
			Group: 1, Image: 0, AxisX: 0, AxisY: 0, SharedPalette: false,
			PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{42}}), Palette: v1TestPalette(),
		},
	}

	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, true, sprites); err != nil {
		t.Fatalf("SerializeV1 returned error: %v", err)
	}

	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}

	if table.Header.Version != [4]byte{1, 0, 0, 1} {
		t.Errorf("expected version {1,0,0,1}, got %v", table.Header.Version)
	}
	if !table.Header.SharedPalette {
		t.Errorf("expected header SharedPalette true")
	}
	if table.Header.ImageCount != 3 {
		t.Errorf("expected ImageCount 3, got %d", table.Header.ImageCount)
	}
	if table.Header.GroupCount != 2 {
		t.Errorf("expected GroupCount 2 (distinct groups 0 and 1), got %d", table.Header.GroupCount)
	}
	if len(table.Sprites) != 3 {
		t.Fatalf("expected 3 sprites, got %d", len(table.Sprites))
	}

	wantMeta := []struct {
		group, image, axisX, axisY int
		sharedPalette              bool
	}{
		{0, 0, 5, -3, false},
		{0, 1, 1, 2, true},
		{1, 0, 0, 0, false},
	}
	for i, want := range wantMeta {
		got := table.Sprites[i]
		if got.Group != want.group || got.Image != want.image {
			t.Errorf("sprite %d: expected (group,image)=(%d,%d), got (%d,%d)", i, want.group, want.image, got.Group, got.Image)
		}
		if got.AxisX != want.axisX || got.AxisY != want.axisY {
			t.Errorf("sprite %d: expected axis (%d,%d), got (%d,%d)", i, want.axisX, want.axisY, got.AxisX, got.AxisY)
		}
		if got.SharedPalette != want.sharedPalette {
			t.Errorf("sprite %d: expected SharedPalette %v, got %v", i, want.sharedPalette, got.SharedPalette)
		}
	}

	wantPixels := []*PCXImage{spriteAPixels, spriteBPixels, {Width: 1, Height: 1, Pixels: []byte{42}}}
	for i, want := range wantPixels {
		entry := table.Sprites[i]
		raw := make([]byte, entry.Length)
		if _, err := bytes.NewReader(buf.Bytes()).ReadAt(raw, entry.Offset); err != nil {
			t.Fatalf("sprite %d: reading pixel data at offset %d: %v", i, entry.Offset, err)
		}
		decoded, err := DecodePCX(raw)
		if err != nil {
			t.Fatalf("sprite %d: DecodePCX: %v", i, err)
		}
		if decoded.Width != want.Width || decoded.Height != want.Height {
			t.Errorf("sprite %d: expected dimensions %dx%d, got %dx%d", i, want.Width, want.Height, decoded.Width, decoded.Height)
		}
		if !bytesEqual(decoded.Pixels, want.Pixels) {
			t.Errorf("sprite %d: expected pixels %v, got %v", i, want.Pixels, decoded.Pixels)
		}
	}
}

func TestSerializeV1_ZeroSprites_ProducesHeaderOnlyFileThatReparsesEmpty(t *testing.T) {
	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, nil); err != nil {
		t.Fatalf("SerializeV1 returned error: %v", err)
	}

	if buf.Len() != headerSize {
		t.Errorf("expected a %d-byte header-only file, got %d bytes", headerSize, buf.Len())
	}

	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("re-parsing serialized file: %v", err)
	}
	if len(table.Sprites) != 0 {
		t.Errorf("expected 0 sprites, got %d", len(table.Sprites))
	}
	if table.Header.GroupCount != 0 || table.Header.ImageCount != 0 {
		t.Errorf("expected GroupCount=ImageCount=0, got GroupCount=%d ImageCount=%d", table.Header.GroupCount, table.Header.ImageCount)
	}
}

func TestSerializeV1_LinkedSprite_PreservesLinkageAndTargetPixelsSurviveRoundTrip(t *testing.T) {
	targetPixels := &PCXImage{Width: 3, Height: 2, Pixels: []byte{1, 2, 3, 4, 5, 6}}

	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, targetPixels), Palette: v1TestPalette()},
		{Group: 0, Image: 1, SharedPalette: true, LinkedIndex: 0}, // links to sprite 0, no PixelData
	}

	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, true, sprites); err != nil {
		t.Fatalf("SerializeV1 returned error: %v", err)
	}

	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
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
	if !linked.SharedPalette {
		t.Errorf("expected linked sprite SharedPalette true")
	}

	// The sprite it links to must still carry its full, undamaged pixel
	// data after the round trip.
	target := table.Sprites[linked.LinkedIndex]
	raw := make([]byte, target.Length)
	if _, err := bytes.NewReader(buf.Bytes()).ReadAt(raw, target.Offset); err != nil {
		t.Fatalf("reading linked target pixel data: %v", err)
	}
	decoded, err := DecodePCX(raw)
	if err != nil {
		t.Fatalf("DecodePCX on linked target: %v", err)
	}
	if !bytesEqual(decoded.Pixels, targetPixels.Pixels) {
		t.Errorf("expected linked target pixels %v, got %v", targetPixels.Pixels, decoded.Pixels)
	}
}

func TestSerializeV1_LinkedIndexOutOfBounds_ReturnsError(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, SharedPalette: true, LinkedIndex: 7}, // no sprite at index 7
	}

	var buf bytes.Buffer
	err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites)

	if err == nil || !strings.Contains(err.Error(), "out-of-range index 7") {
		t.Fatalf("err = %v, want one containing \"out-of-range index 7\"", err)
	}
}

func TestSerializeV1_SelfReferencingLinkedIndex_ReturnsError(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, SharedPalette: true, LinkedIndex: 0}, // links to itself, no PixelData anywhere
	}

	var buf bytes.Buffer
	err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites)

	if err == nil || !strings.Contains(err.Error(), "links to itself") {
		t.Fatalf("err = %v, want one containing \"links to itself\"", err)
	}
}

// failingWriter always returns an error, used to verify SerializeV1
// propagates write failures instead of swallowing them.
type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) {
	return 0, errors.New("simulated write failure")
}

func TestSerializeV1_WriterError_IsPropagated(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
	}

	err := SerializeV1(failingWriter{}, [4]byte{1, 0, 0, 1}, false, sprites)

	if err == nil {
		t.Fatalf("expected the writer's error to be propagated, got nil")
	}
}

// readBackV1Pixels serializes sprites and returns, for sprite i, the pixels
// ResolveV1Pixels reads back.
func readBackV1Pixels(t *testing.T, sprites []V1WriteSprite, i int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites); err != nil {
		t.Fatalf("SerializeV1: %v", err)
	}
	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("ParseV1: %v", err)
	}
	img, err := ResolveV1Pixels(table, bytes.NewReader(buf.Bytes()), i)
	if err != nil {
		t.Fatalf("ResolveV1Pixels(%d): %v", i, err)
	}
	return img.Pixels
}

func TestSerializeV1_EmptyNonSharedSpriteLinkedToIndexZero_ReadsBackSpriteZeroPixels(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 2, Height: 1, Pixels: []byte{7, 8}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, Palette: v1TestPalette(), LinkedIndex: 0},
	}
	if got := readBackV1Pixels(t, sprites, 1); !bytes.Equal(got, []byte{7, 8}) {
		t.Errorf("pixels = %v, want [7 8]", got)
	}
}

func TestSerializeV1_EmptySpriteWithForwardLink_ReadsBackTargetPixels(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, Palette: v1TestPalette(), LinkedIndex: 2},
		{Group: 0, Image: 2, PixelData: mustEncodePCX(t, &PCXImage{Width: 3, Height: 1, Pixels: []byte{4, 5, 6}}), Palette: v1TestPalette()},
	}
	if got := readBackV1Pixels(t, sprites, 1); !bytes.Equal(got, []byte{4, 5, 6}) {
		t.Errorf("pixels = %v, want [4 5 6]", got)
	}
}

func TestSerializeV1_EmptySharedSpriteAfterOtherPixels_ReadsBackLinkTargetPixels(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 2, Height: 1, Pixels: []byte{1, 1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, PixelData: mustEncodePCX(t, &PCXImage{Width: 3, Height: 1, Pixels: []byte{2, 2, 2}}), SharedPalette: true},
		{Group: 0, Image: 2, SharedPalette: true, LinkedIndex: 0},
	}
	if got := readBackV1Pixels(t, sprites, 2); !bytes.Equal(got, []byte{1, 1}) {
		t.Errorf("pixels = %v, want [1 1]", got)
	}
}

// Guard against needless copies.
func TestSerializeV1_EmptyNonSharedSpriteWithBackwardLink_IsWrittenWithoutCopy(t *testing.T) {
	data := mustEncodePCX(t, &PCXImage{Width: 2, Height: 1, Pixels: []byte{7, 8}})
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, PixelData: data, Palette: v1TestPalette()},
		{Group: 0, Image: 2, Palette: v1TestPalette(), LinkedIndex: 1},
	}
	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites); err != nil {
		t.Fatal(err)
	}
	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Sprites[2].Length; got != V1PaletteBlockSize {
		t.Errorf("sprite 2 Length = %d, want %d (palette block only)", got, V1PaletteBlockSize)
	}
	if got := readBackV1Pixels(t, sprites, 2); !bytes.Equal(got, []byte{7, 8}) {
		t.Errorf("pixels = %v, want [7 8]", got)
	}
}

func TestSerializeV1_LinkCycleAmongEmptySprites_ReturnsError(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, Palette: v1TestPalette(), LinkedIndex: 2},
		{Group: 0, Image: 2, Palette: v1TestPalette(), LinkedIndex: 1},
	}
	var buf bytes.Buffer
	err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites)
	if err == nil || !strings.Contains(err.Error(), "never reaches") {
		t.Fatalf("err = %v, want one containing \"never reaches\"", err)
	}
}

func TestSerializeV1_LinkFix_DoesNotModifyInputSprites(t *testing.T) {
	palA := make([]byte, V1PaletteBlockSize)
	palA[3] = 1
	palB := make([]byte, V1PaletteBlockSize)
	palB[3] = 2
	pix := func(b byte) []byte { return mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{b}}) }
	cases := map[string][]V1WriteSprite{
		"copy of pixels": {
			{Group: 0, Image: 0, PixelData: pix(1), Palette: palA},
			{Group: 0, Image: 1, Palette: palB, LinkedIndex: 0},
		},
		"copy with palette kept": {
			{Group: 0, Image: 0, PixelData: pix(1), Palette: palA},
			{Group: 1, Image: 0, PixelData: pix(2), Palette: palB},
			{Group: 0, Image: 0, SharedPalette: true, LinkedIndex: 0},
		},
	}
	for name, sprites := range cases {
		t.Run(name, func(t *testing.T) {
			before := make([]V1WriteSprite, len(sprites))
			copy(before, sprites)
			if err := SerializeV1(&bytes.Buffer{}, [4]byte{1, 0, 0, 1}, false, sprites); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(sprites, before) {
				t.Errorf("input modified: %+v, was %+v", sprites, before)
			}
		})
	}
}

func TestSerializeV1_MissingOwnPalette_ReturnsError(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()[:10]},
	}
	err := SerializeV1(&bytes.Buffer{}, [4]byte{1, 0, 0, 1}, false, sprites)
	if err == nil || !strings.Contains(err.Error(), "needs its own 768-byte Palette, got 10 bytes") {
		t.Fatalf("err = %v, want one naming the missing 768-byte Palette", err)
	}
}

func TestSerializeV1_TwoHopEmptyChain_ReadsBackFinalTargetPixels(t *testing.T) {
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: v1TestPalette()},
		{Group: 0, Image: 1, Palette: v1TestPalette(), LinkedIndex: 2}, // 1 -> 2 -> 3
		{Group: 0, Image: 2, Palette: v1TestPalette(), LinkedIndex: 3},
		{Group: 0, Image: 3, PixelData: mustEncodePCX(t, &PCXImage{Width: 2, Height: 1, Pixels: []byte{8, 9}}), Palette: v1TestPalette()},
	}
	for _, i := range []int{1, 2} {
		if got := readBackV1Pixels(t, sprites, i); !bytes.Equal(got, []byte{8, 9}) {
			t.Errorf("sprite %d pixels = %v, want [8 9]", i, got)
		}
	}
}

func TestSerializeV1_EmptySharedOriginSpriteAfterOtherPalette_KeepsPreviousEntryPalette(t *testing.T) {
	palA := make([]byte, V1PaletteBlockSize)
	palA[3], palA[4], palA[5] = 1, 2, 3
	palB := make([]byte, V1PaletteBlockSize)
	palB[3], palB[4], palB[5] = 40, 50, 60
	sprites := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{1}}), Palette: palA},
		{Group: 1, Image: 0, PixelData: mustEncodePCX(t, &PCXImage{Width: 1, Height: 1, Pixels: []byte{2}}), Palette: palB},
		// Once it carries pixels, a shared (0,0) sprite would take sprite
		// 0's palette; as a Length 0 sprite it read the previous entry's (B).
		{Group: 0, Image: 0, SharedPalette: true, LinkedIndex: 0},
	}
	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, sprites); err != nil {
		t.Fatal(err)
	}
	table, err := ParseV1(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := ResolveV1Palette(table, bytes.NewReader(buf.Bytes()), 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p[1].R != 40 || p[1].G != 50 || p[1].B != 60 {
		t.Errorf("palette color 1 = %+v, want (40,50,60)", p[1])
	}
	if got := readBackV1Pixels(t, sprites, 2); !bytes.Equal(got, []byte{1}) {
		t.Errorf("pixels = %v, want [1]", got)
	}
}
