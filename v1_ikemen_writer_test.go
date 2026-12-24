package sff

import (
	"bytes"
	"strings"
	"testing"
)

func writerPCX(t *testing.T, w, h, seed, colours int) []byte {
	t.Helper()
	px := make([]byte, w*h)
	for i := range px {
		px[i] = byte((i + seed) % colours)
	}
	return mustEncodePCX(t, &PCXImage{Width: w, Height: h, Pixels: px})
}

func serializeToBytes(t *testing.T, shared bool, sprites []V1WriteSprite) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, shared, sprites); err != nil {
		t.Fatalf("SerializeV1: %v", err)
	}
	return buf.Bytes()
}

func TestEncodePCX_EndsWithThePaletteMarker(t *testing.T) {
	data := mustEncodePCX(t, &PCXImage{Width: 2, Height: 1, Pixels: []byte{1, 2}})
	if data[len(data)-1] != 0x0C {
		t.Errorf("last byte = %#x, want 0x0C", data[len(data)-1])
	}
	img, err := DecodePCX(data)
	if err != nil || img.Pixels[0] != 1 || img.Pixels[1] != 2 {
		t.Errorf("DecodePCX = %v, %v", img, err)
	}
}

func TestEncodePCX_RefusesAWidthThatDoesNotFitTheHeader(t *testing.T) {
	_, err := EncodePCX(&PCXImage{Width: 65535, Height: 1, Pixels: make([]byte, 65535)})
	if err == nil {
		t.Fatal("EncodePCX accepted a width of 65535, whose line length does not fit 16 bits")
	}
}

// Sprites written by SerializeV1 are read by Ikemen GO's rules (the oracle) as asked,
// including a pixel of index 12, the byte that is also the palette marker.
func TestSerializeV1_WritesSheetsIkemenGOReadsAsAsked(t *testing.T) {
	palA, palB := oraclePalette(1), oraclePalette(2)
	sheets := map[string][]V1WriteSprite{
		"own palettes and index 12 in the pixels": {
			{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
			{Group: 0, Image: 1, PixelData: writerPCX(t, 20, 10, 3, 14), Palette: palB},
			{Group: 0, Image: 2, SharedPalette: true, PixelData: writerPCX(t, 20, 10, 5, 14)},
		},
		"a zero-length sprite whose link is not the sprite before it": {
			{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
			{Group: 0, Image: 1, PixelData: writerPCX(t, 3, 3, 1, 5), Palette: palB},
			{Group: 0, Image: 2, LinkedIndex: 0},
			{Group: 0, Image: 3, SharedPalette: true, PixelData: writerPCX(t, 2, 2, 2, 5)},
		},
		"a link to a later sprite is written as a copy": {
			{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
			{Group: 0, Image: 1, LinkedIndex: 2},
			{Group: 0, Image: 2, PixelData: writerPCX(t, 3, 3, 1, 5), Palette: palB},
		},
		"pixel data written without the marker gets one before its palette": {
			{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
			{Group: 0, Image: 1, PixelData: mustEncodePCXWithoutMarker(t, 13, 1, 12), Palette: palB},
		},
		"a pixel stream that ends with a legitimate 0x0C and a palette after it": {
			{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
			{Group: 0, Image: 1, PixelData: append(mustEncodePCXWithoutMarker(t, 13, 1, 12), 0x0C), Palette: palB},
		},
	}
	for name, sprites := range sheets {
		checkAgainstOracle(t, name, serializeToBytes(t, false, sprites))
	}
}

// mustEncodePCXWithoutMarker is a 1-row image of w pixels all of index value, without the marker EncodePCX adds.
func mustEncodePCXWithoutMarker(t *testing.T, w, h, value int) []byte {
	t.Helper()
	px := bytes.Repeat([]byte{byte(value)}, w*h)
	data := mustEncodePCX(t, &PCXImage{Width: w, Height: h, Pixels: px})
	return data[:len(data)-1]
}

func TestSerializeV1_RefusesWhatTheFormatCannotHold(t *testing.T) {
	good := V1WriteSprite{Group: 1, Image: 1, PixelData: writerPCX(t, 2, 2, 0, 3), Palette: v1TestPalette()}
	cases := map[string]V1WriteSprite{
		"group 70000":   {Group: 70000, Image: 1, PixelData: good.PixelData, Palette: good.Palette},
		"image -1":      {Group: 1, Image: -1, PixelData: good.PixelData, Palette: good.Palette},
		"axis 40000":    {Group: 1, Image: 1, AxisX: 40000, PixelData: good.PixelData, Palette: good.Palette},
		"link 70000":    {Group: 1, Image: 1, LinkedIndex: 70000},
		"no palette":    {Group: 1, Image: 1, PixelData: good.PixelData},
		"short palette": {Group: 1, Image: 1, PixelData: good.PixelData, Palette: make([]byte, 700)},
	}
	for name, s := range cases {
		var buf bytes.Buffer
		err := SerializeV1(&buf, [4]byte{1, 0, 0, 1}, false, []V1WriteSprite{{Group: 0, Image: 0, PixelData: good.PixelData, Palette: good.Palette}, s})
		if err == nil {
			t.Errorf("%s: SerializeV1 succeeded", name)
			continue
		}
		if !strings.Contains(err.Error(), "sprite 1") {
			t.Errorf("%s: error %q does not name the sprite", name, err)
		}
	}
}

// Removing a sprite leaves the others as Ikemen GO reads them, whoever shared its palette or linked to it.
func TestRemoveV1Sprite_LeavesTheOtherSpritesAsIkemenGOReadsThem(t *testing.T) {
	palA, palB := oraclePalette(1), oraclePalette(2)
	sheet := []V1WriteSprite{
		{Group: 0, Image: 0, PixelData: writerPCX(t, 4, 3, 0, 5), Palette: palA},
		{Group: 0, Image: 1, PixelData: writerPCX(t, 3, 3, 1, 5), Palette: palB},
		{Group: 0, Image: 2, LinkedIndex: 1},
		{Group: 0, Image: 3, SharedPalette: true, PixelData: writerPCX(t, 2, 2, 2, 5)},
		{Group: 0, Image: 4, LinkedIndex: 0},
		{Group: 0, Image: 5, SharedPalette: true, PixelData: writerPCX(t, 5, 2, 3, 5)},
	}
	for _, key := range []int{0, 1, 2, 3, 4, 5} {
		out, err := RemoveV1Sprite(sheet, 0, key)
		if err != nil {
			t.Fatalf("remove %d: %v", key, err)
		}
		written := serializeToBytes(t, false, out)
		original := readIkemenSheet(serializeToBytes(t, false, sheet))
		after := readIkemenSheet(written)
		if after.err != nil || original.err != nil {
			t.Fatalf("remove %d: oracle: %v %v", key, original.err, after.err)
		}
		want := original.byKey()
		got := after.byKey()
		for k, w := range want {
			if k[1] == key {
				continue
			}
			g, ok := got[k]
			if !ok || g.w != w.w || g.h != w.h || !bytes.Equal(g.indices, w.indices) {
				t.Errorf("remove %d: sprite %v changed", key, k)
				continue
			}
			for c := 0; c < 256; c++ {
				if g.palette[c] != w.palette[c] {
					t.Errorf("remove %d: sprite %v palette entry %d changed", key, k, c)
					break
				}
			}
		}
	}
}

func TestSerializeV2_RefusesWhatTheFormatCannotHold(t *testing.T) {
	bank := []V2WritePalette{{Group: 1, Number: 1, ColorCount: 4, ColorData: make([]byte, 16)}}
	good := V2WriteSprite{Group: 1, Image: 1, Width: 1, Height: 1, Format: V2FormatRaw, ColorDepth: 8, PixelData: []byte{1}}
	with := func(f func(*V2WriteSprite)) V2WriteSprite {
		s := good
		f(&s)
		return s
	}
	cases := map[string]V2WriteSprite{
		"group 70000": with(func(s *V2WriteSprite) { s.Group = 70000 }),
		"width 70000": with(func(s *V2WriteSprite) { s.Width = 70000 }),
		"axis -40000": with(func(s *V2WriteSprite) { s.AxisY = -40000 }),
		"bank 70000":  with(func(s *V2WriteSprite) { s.PaletteIndex = 70000 }),
		"image -1":    with(func(s *V2WriteSprite) { s.Image = -1 }),
	}
	for name, s := range cases {
		err := SerializeV2(&bytes.Buffer{}, [4]byte{0, 1, 0, 2}, []V2WriteSprite{good, s}, bank)
		if err == nil {
			t.Errorf("%s: SerializeV2 succeeded", name)
		} else if !strings.Contains(err.Error(), "sprite 1") {
			t.Errorf("%s: error %q does not name the sprite", name, err)
		}
	}
}
