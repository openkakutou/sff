package sff

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// rawV1 is one subheader and its bytes as a file holds them, written without
// any rule of this package, so a sheet can have the shapes real files have.
type rawV1 struct {
	group, image, axisX, axisY int
	link                       int
	ps                         byte
	data                       []byte
}

func rawV1Sheet(entries []rawV1) []byte {
	out := make([]byte, 512)
	copy(out, "ElecbyteSpr\x00")
	out[15] = 1
	binary.LittleEndian.PutUint32(out[20:], uint32(len(entries)))
	binary.LittleEndian.PutUint32(out[24:], 512)
	at := 512
	for i, e := range entries {
		next := at + 32 + len(e.data)
		if i == len(entries)-1 {
			next = 0
		}
		sub := make([]byte, 32)
		binary.LittleEndian.PutUint32(sub[0:], uint32(next))
		binary.LittleEndian.PutUint32(sub[4:], uint32(len(e.data)))
		binary.LittleEndian.PutUint16(sub[8:], uint16(int16(e.axisX)))
		binary.LittleEndian.PutUint16(sub[10:], uint16(int16(e.axisY)))
		binary.LittleEndian.PutUint16(sub[12:], uint16(e.group))
		binary.LittleEndian.PutUint16(sub[14:], uint16(e.image))
		binary.LittleEndian.PutUint16(sub[16:], uint16(e.link))
		sub[18] = e.ps
		out = append(out, sub...)
		out = append(out, e.data...)
		at = next
	}
	return out
}

func oraclePalette(seed int) []byte {
	p := make([]byte, 768)
	for k := 0; k < 256; k++ {
		p[k*3] = byte(k*20 + seed)
		p[k*3+1] = byte(k*7 + seed*3)
		p[k*3+2] = byte(k * 11)
	}
	return p
}

// oraclePCX is a w x h 8-bit PCX whose pixel i is (i+seed) mod colours, ended by the 0x0C marker.
func oraclePCX(t *testing.T, w, h, seed, colours int) []byte {
	t.Helper()
	px := make([]byte, w*h)
	for i := range px {
		px[i] = byte((i + seed) % colours)
	}
	data, err := EncodePCX(&PCXImage{Width: w, Height: h, BytesPerPixel: 1, Pixels: px})
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || data[len(data)-1] != 0x0C {
		data = append(data, 0x0C)
	}
	return data
}

func oracleOwn(t *testing.T, w, h, seed, colours, paletteSeed int) []byte {
	return append(oraclePCX(t, w, h, seed, colours), oraclePalette(paletteSeed)...)
}

// checkAgainstOracle compares every function that resolves a v1 sprite with
// the oracle, which follows Ikemen GO's loadSff.
func checkAgainstOracle(t *testing.T, name string, data []byte) {
	t.Helper()
	oracle := readIkemenSheet(data)
	if oracle.err != nil {
		t.Fatalf("%s: the oracle cannot load the sheet: %v", name, oracle.err)
	}
	r := bytes.NewReader(data)
	table, err := ParseV1(r)
	if err != nil {
		t.Fatalf("%s: ParseV1: %v", name, err)
	}
	for i, want := range oracle.sprites {
		img, perr := ResolveV1Pixels(table, r, i)
		if want.picture.indices == nil {
			if perr == nil {
				t.Errorf("%s: sprite %d (group %d, image %d): the oracle shows nothing, ResolveV1Pixels gave %dx%d", name, i, want.group, want.image, img.Width, img.Height)
			}
			continue
		}
		if perr != nil {
			t.Errorf("%s: sprite %d (group %d, image %d): ResolveV1Pixels: %v", name, i, want.group, want.image, perr)
			continue
		}
		if img.Width != want.picture.w || img.Height != want.picture.h || !bytes.Equal(img.Pixels, want.picture.indices) {
			t.Errorf("%s: sprite %d (group %d, image %d): pixels differ from the oracle (%dx%d against %dx%d)", name, i, want.group, want.image, img.Width, img.Height, want.picture.w, want.picture.h)
		}
		pal, err := ResolveV1Palette(table, r, i, nil)
		if err != nil {
			t.Errorf("%s: sprite %d: ResolveV1Palette: %v", name, i, err)
			continue
		}
		for k := 0; k < 256; k++ {
			o := want.picture.palette[k]
			if pal[k].R != o.R || pal[k].G != o.G || pal[k].B != o.B {
				t.Errorf("%s: sprite %d (group %d, image %d): palette entry %d is %v, the oracle has %v", name, i, want.group, want.image, k, pal[k], o)
				break
			}
		}
	}
	// PaletteOwner partitions the sprites as the oracle's palette numbers do, and a
	// palette file's palette (number 0) belongs to the sprites owned by FirstSpriteWithBytes
	ownerOf := map[int]int{}
	for i, want := range oracle.sprites {
		if want.picture.indices == nil {
			continue
		}
		owner := table.PaletteOwner(i)
		if known, ok := ownerOf[want.picture.paletteID]; ok && known != owner {
			t.Errorf("%s: sprite %d: PaletteOwner %d, other sprites with palette number %d have %d", name, i, owner, want.picture.paletteID, known)
		}
		ownerOf[want.picture.paletteID] = owner
		if (want.picture.paletteID == 0) != (owner == table.FirstSpriteWithBytes()) {
			t.Errorf("%s: sprite %d: PaletteOwner %d and palette number %d disagree about the first palette", name, i, owner, want.picture.paletteID)
		}
	}
	// the palettes a palette file replaces (char.go RemapPal): number 0, and those of sprites (0,0) and (9000,0)
	recoloured := map[int]bool{0: true}
	for _, key := range []oracleKey{{0, 0}, {9000, 0}} {
		if p, ok := oracle.byKey()[key]; ok && p.indices != nil {
			recoloured[p.paletteID] = true
		}
	}
	for i, want := range oracle.sprites {
		if want.picture.indices != nil && table.RecolouredByPaletteFile(i) != recoloured[want.picture.paletteID] {
			t.Errorf("%s: sprite %d: RecolouredByPaletteFile = %v, the oracle says %v", name, i, table.RecolouredByPaletteFile(i), recoloured[want.picture.paletteID])
		}
	}
	groups, err := Load(r)
	if err != nil {
		t.Errorf("%s: Load: %v", name, err)
		return
	}
	first := oracle.byKey()
	for _, g := range groups {
		for _, s := range g.Sprites {
			want := first[oracleKey{s.Group, s.Image}]
			if want.indices != nil && s.Palette != want.paletteID {
				t.Errorf("%s: Load: sprite (group %d, image %d) has palette number %d, the oracle has %d (a palette file would not repoint the same sprites)", name, s.Group, s.Image, s.Palette, want.paletteID)
			}
			if s.Width != want.w || s.Height != want.h {
				t.Errorf("%s: Load: sprite (group %d, image %d) is %dx%d, the oracle has %dx%d", name, s.Group, s.Image, s.Width, s.Height, want.w, want.h)
			}
		}
	}
	for key, want := range first {
		if want.indices == nil {
			continue
		}
		pixels, w, h, err := ResolveSpritePixels(r, key[0], key[1], nil)
		if err != nil {
			t.Errorf("%s: ResolveSpritePixels (group %d, image %d): %v", name, key[0], key[1], err)
			continue
		}
		if w != want.w || h != want.h {
			t.Errorf("%s: ResolveSpritePixels (group %d, image %d) is %dx%d, the oracle has %dx%d", name, key[0], key[1], w, h, want.w, want.h)
			continue
		}
		rgba := want.rgba()
		for k := range pixels {
			if pixels[k].A == 0 && rgba[k].A == 0 {
				continue
			}
			if pixels[k] != rgba[k] {
				t.Errorf("%s: ResolveSpritePixels (group %d, image %d): pixel %d is %v, the oracle has %v", name, key[0], key[1], k, pixels[k], rgba[k])
				break
			}
		}
	}
}

func TestV1Readers_AgreeWithIkemenGO_OnTheShapesRealSheetsHave(t *testing.T) {
	cases := map[string][]rawV1{
		"a zero-length sprite draws the sprite its link names, not the one before": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: oracleOwn(t, 3, 3, 1, 5, 2)},
			{group: 0, image: 2, link: 0},
		},
		"a sprite with bytes of its own draws them whatever its link says": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: oracleOwn(t, 3, 3, 1, 5, 2)},
			{group: 0, image: 2, link: 1, data: oracleOwn(t, 2, 5, 2, 5, 3)},
		},
		"a sprite that shares a palette takes the palette of the last sprite with bytes": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: oracleOwn(t, 3, 3, 1, 5, 2)},
			{group: 0, image: 2, link: 0},
			{group: 0, image: 3, ps: 1, data: oraclePCX(t, 2, 2, 2, 5)},
		},
		"a chain of zero-length sprites": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: oracleOwn(t, 3, 3, 1, 5, 2)},
			{group: 0, image: 2, link: 0},
			{group: 0, image: 3, link: 2},
			{group: 0, image: 4, link: 1},
		},
		"a first sprite that shares its palette still has it at the end of its bytes": {
			{group: 0, image: 0, ps: 1, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, ps: 1, data: oraclePCX(t, 3, 3, 1, 5)},
		},
		"sprite (0,0) after another sprite shares as the flag says": {
			{group: 1, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 0, ps: 1, data: oraclePCX(t, 3, 3, 1, 5)},
			{group: 1, image: 1, data: oracleOwn(t, 3, 3, 2, 5, 3)},
		},
		"the body of a character shares the palette of the portrait before it: a palette file recolours it through (0,0)": {
			{group: 9000, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 9000, image: 1, data: oracleOwn(t, 3, 3, 1, 5, 2)},
			{group: 0, image: 0, ps: 1, data: oraclePCX(t, 2, 2, 2, 5)},
			{group: 0, image: 1, ps: 1, data: oraclePCX(t, 2, 3, 2, 5)},
			{group: 5, image: 0, data: oracleOwn(t, 3, 3, 3, 5, 4)},
			{group: 5, image: 1, ps: 1, data: oraclePCX(t, 2, 2, 1, 5)},
		},
		"index 12 inside the pixels is not the marker": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: oracleOwn(t, 20, 10, 3, 14, 2)},
			{group: 0, image: 2, ps: 1, data: oraclePCX(t, 20, 10, 5, 14)},
		},
		"a sprite with no marker takes its palette at the end": {
			{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
			{group: 0, image: 1, data: append(oraclePCX(t, 3, 3, 1, 5)[:len(oraclePCX(t, 3, 3, 1, 5))-1], oraclePalette(2)...)},
		},
	}
	for name, entries := range cases {
		checkAgainstOracle(t, name, rawV1Sheet(entries))
	}
}

// v2Sheet is a v2 sheet whose palette table is written as given, so repeated
// keys and links that do not follow the rules of SerializeV2 can be made.
type rawV2Palette struct {
	group, number, link int
	colours             []byte // 4 bytes a colour, empty: a link
}

type rawV2Sprite struct {
	group, image, w, h, link, palette int
	data                              []byte // empty: a link
}

func rawV2Sheet(minor byte, palettes []rawV2Palette, sprites []rawV2Sprite) []byte {
	const header = 64
	spriteTable := header
	paletteTable := spriteTable + 28*len(sprites)
	literal := paletteTable + 16*len(palettes)
	var data []byte
	out := make([]byte, header)
	copy(out, "ElecbyteSpr\x00")
	out[13] = minor
	out[15] = 2
	pal := make([]byte, 0)
	for _, p := range palettes {
		e := make([]byte, 16)
		binary.LittleEndian.PutUint16(e[0:], uint16(p.group))
		binary.LittleEndian.PutUint16(e[2:], uint16(p.number))
		binary.LittleEndian.PutUint16(e[4:], uint16(len(p.colours)/4))
		binary.LittleEndian.PutUint16(e[6:], uint16(p.link))
		binary.LittleEndian.PutUint32(e[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(e[12:], uint32(len(p.colours)))
		data = append(data, p.colours...)
		pal = append(pal, e...)
	}
	spr := make([]byte, 0)
	for _, s := range sprites {
		e := make([]byte, 28)
		binary.LittleEndian.PutUint16(e[0:], uint16(s.group))
		binary.LittleEndian.PutUint16(e[2:], uint16(s.image))
		binary.LittleEndian.PutUint16(e[4:], uint16(s.w))
		binary.LittleEndian.PutUint16(e[6:], uint16(s.h))
		binary.LittleEndian.PutUint16(e[12:], uint16(s.link))
		e[14] = V2FormatRaw
		e[15] = 8
		binary.LittleEndian.PutUint32(e[16:], uint32(len(data)))
		binary.LittleEndian.PutUint32(e[20:], uint32(len(s.data)))
		binary.LittleEndian.PutUint16(e[24:], uint16(s.palette))
		data = append(data, s.data...)
		spr = append(spr, e...)
	}
	binary.LittleEndian.PutUint32(out[36:], uint32(spriteTable))
	binary.LittleEndian.PutUint32(out[40:], uint32(len(sprites)))
	binary.LittleEndian.PutUint32(out[44:], uint32(paletteTable))
	binary.LittleEndian.PutUint32(out[48:], uint32(len(palettes)))
	binary.LittleEndian.PutUint32(out[52:], uint32(literal))
	binary.LittleEndian.PutUint32(out[60:], uint32(literal+len(data)))
	out = append(out, spr...)
	out = append(out, pal...)
	return append(out, data...)
}

func colours(seed int) []byte {
	p := make([]byte, 16*4)
	for k := 0; k < 16; k++ {
		p[k*4], p[k*4+1], p[k*4+2], p[k*4+3] = byte(k*10+seed), byte(seed), byte(k), 255
	}
	return p
}

// checkV2AgainstOracle compares the palette and the pixels of every sprite of a v2 sheet.
func checkV2AgainstOracle(t *testing.T, name string, data []byte) {
	t.Helper()
	oracle := readIkemenSheet(data)
	if oracle.err != nil {
		t.Fatalf("%s: the oracle cannot load the sheet: %v", name, oracle.err)
	}
	r := bytes.NewReader(data)
	for key, want := range oracle.byKey() {
		pixels, w, h, err := ResolveSpritePixels(r, key[0], key[1], nil)
		if want.indices == nil && want.pixels == nil {
			if err == nil {
				t.Errorf("%s: (group %d, image %d): the oracle shows nothing, ResolveSpritePixels gave %dx%d", name, key[0], key[1], w, h)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: (group %d, image %d): ResolveSpritePixels: %v", name, key[0], key[1], err)
			continue
		}
		rgba := want.rgba()
		if w != want.w || h != want.h || len(pixels) != len(rgba) {
			t.Errorf("%s: (group %d, image %d) is %dx%d, the oracle has %dx%d", name, key[0], key[1], w, h, want.w, want.h)
			continue
		}
		for k := range pixels {
			if pixels[k].A == 0 && rgba[k].A == 0 {
				continue
			}
			if pixels[k] != rgba[k] {
				t.Errorf("%s: (group %d, image %d): pixel %d is %v, the oracle has %v", name, key[0], key[1], k, pixels[k], rgba[k])
				break
			}
		}
	}
}

func TestV2Readers_AgreeWithIkemenGO_OnTheShapesRealSheetsHave(t *testing.T) {
	px := []byte{1, 2, 3, 4}
	cases := map[string]struct {
		palettes []rawV2Palette
		sprites  []rawV2Sprite
	}{
		"a bank whose key an earlier bank has gets the colours of that bank": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}, {group: 1, number: 2, colours: colours(2)}, {group: 1, number: 2, colours: colours(3)}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, w: 2, h: 2, palette: 2, data: px}},
		},
		"a bank linked to a later bank gets the first bank": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}, {group: 1, number: 2, link: 2}, {group: 1, number: 3, colours: colours(3)}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, w: 2, h: 2, palette: 1, data: px}},
		},
		"a bank linked to an earlier bank": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}, {group: 1, number: 2, colours: colours(2)}, {group: 1, number: 3, link: 1}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, w: 2, h: 2, palette: 2, data: px}},
		},
		"a sprite whose bank index is out of range gets the first bank": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}, {group: 1, number: 2, colours: colours(2)}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, w: 2, h: 2, palette: 9, data: px}},
		},
		"a linked sprite keeps its own bank": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}, {group: 1, number: 2, colours: colours(2)}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, w: 2, h: 2, palette: 0, data: px}, {group: 0, image: 1, link: 0, palette: 1}},
		},
		"a sprite linked to a later sprite shows nothing": {
			palettes: []rawV2Palette{{group: 1, number: 1, colours: colours(1)}},
			sprites:  []rawV2Sprite{{group: 0, image: 0, link: 1}, {group: 0, image: 1, w: 2, h: 2, data: px}},
		},
	}
	for name, c := range cases {
		for _, minor := range []byte{0, 1} {
			checkV2AgainstOracle(t, name, rawV2Sheet(minor, c.palettes, c.sprites))
		}
	}
}
