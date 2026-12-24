package sff

import (
	"encoding/binary"
	"fmt"
	"image/color"
)

// This file is the oracle of the v1 and v2 readers: it reads a .sff sheet by the rules of Ikemen GO's loadSff
// (~/.cache/ikemen-go-ref/src/image.go: loadSff, Sprite.readHeader,
// readPcxHeader, read, readHeaderV2, readV2, RlePcxDecode, Sff.loadPalettes,
// Sff.ReadPalette, shareCopy), line by line, for a sheet of type character.
// It is test code: the product code never calls it. Only the pixel codecs of
// the v2 formats (raw, RLE8, RLE5, LZ5, PNG) are the sff library's; every
// rule about where bytes and palettes come from is Ikemen GO's.

type oracleKey [2]int

// oracleSheetIsCharacter is loadSff's sffType == SffTypeChar: only a character's sheet reads its first sprite and
// sprite (0,0) apart. The default is a character's.
var oracleSheetIsCharacter = true

// ikemenPicture is what Ikemen GO has in memory for one sprite after loading.
type ikemenPicture struct {
	w, h         int
	axisX, axisY int
	// pixels are final RGBA, index 0 of a v1 palette transparent; nil when the sprite shows nothing
	pixels []color.RGBA
	// palette is the 256 colours of an indexed sprite, nil for true colour or none
	palette []color.RGBA
	// indices are the palette indices of an indexed sprite
	indices []byte
	// paletteID names the palette the sprite is drawn with: sprites that share one have the same number, and
	// a palette file replaces the palette of number 0 for all of them
	paletteID int
	// paletteOutside is set when the palette Ikemen GO reads starts before the bytes of the sprite
	// (a first sprite shorter than a palette block): what it holds depends on the neighbours in the file
	paletteOutside bool
	// linkedFrom is the table index a zero-length sprite copied, -1 for a sprite with bytes of its own
	linkedFrom int
}

type ikemenSheet struct {
	// pictures in table order (every entry, duplicates included)
	sprites []ikemenSprite
	err     error
}

type ikemenSprite struct {
	group, image int
	picture      ikemenPicture
}

// rgba is what the sprite shows, final colours: index 0 of a v1 palette is transparent, a colour outside the palette is not drawn.
func (p ikemenPicture) rgba() []color.RGBA {
	if p.indices == nil {
		return p.pixels
	}
	out := make([]color.RGBA, len(p.indices))
	for k, index := range p.indices {
		if int(index) < len(p.palette) {
			out[k] = p.palette[index]
		}
	}
	return out
}

// byKey returns the sprites by key; Ikemen GO keeps the first of a duplicate key.
func (s ikemenSheet) byKey() map[oracleKey]ikemenPicture {
	out := map[oracleKey]ikemenPicture{}
	for _, sp := range s.sprites {
		key := oracleKey{sp.group, sp.image}
		if _, seen := out[key]; !seen {
			out[key] = sp.picture
		}
	}
	return out
}

func readIkemenSheet(data []byte) ikemenSheet {
	if len(data) < 64 || string(data[:11]) != "ElecbyteSpr" {
		return ikemenSheet{err: fmt.Errorf("not a sheet")}
	}
	if data[15] == 2 {
		return readIkemenV2(data)
	}
	return readIkemenV1(data)
}

func u16(data []byte, at int) int { return int(binary.LittleEndian.Uint16(data[at:])) }
func u32(data []byte, at int) int { return int(binary.LittleEndian.Uint32(data[at:])) }

// ikemenV1Sprite is the part of a Sprite that the v1 reader fills.
type ikemenV1Sprite struct {
	w, h      int
	indices   []byte // palette indices, w*h; nil when none
	palette   []color.RGBA
	hasPal    bool
	paletteID int
	outside   bool
}

func readIkemenV1(data []byte) ikemenSheet {
	count := u32(data, 20)
	shofs := u32(data, 24)
	var sheet ikemenSheet
	list := make([]*ikemenV1Sprite, 0, count)
	var prev *ikemenV1Sprite
	nextPalette := 0
	for i := 0; i < count; i++ {
		if shofs+32 > len(data) {
			sheet.err = fmt.Errorf("sprite %d: header past the end", i)
			return sheet
		}
		xofs := u32(data, shofs)
		size := u32(data, shofs+4)
		axisX := int(int16(u16(data, shofs+8)))
		axisY := int(int16(u16(data, shofs+10)))
		group := u16(data, shofs+12)
		number := u16(data, shofs+14)
		link := u16(data, shofs+16)
		ps := data[shofs+18]
		spr := &ikemenV1Sprite{}
		picture := ikemenPicture{axisX: axisX, axisY: axisY, linkedFrom: -1}
		if size == 0 {
			if link < i {
				// shareCopy: the size, the pixels and the palette of the sprite it names
				*spr = *list[link]
				picture.linkedFrom = link
			}
		} else {
			isFirst := oracleSheetIsCharacter && (prev == nil || group == 0 && number == 0)
			err := ikemenReadV1(data, shofs+32, size, xofs, int(ps), prev, isFirst, spr, &nextPalette)
			if err != nil {
				sheet.err = fmt.Errorf("sprite %d (group %d, image %d): %w", i, group, number, err)
				return sheet
			}
			prev = spr
		}
		list = append(list, spr)
		picture.w, picture.h = spr.w, spr.h
		if spr.indices != nil && spr.hasPal {
			picture.indices = spr.indices
			picture.paletteID = spr.paletteID
			picture.palette = spr.palette
			picture.paletteOutside = spr.outside
		}
		sheet.sprites = append(sheet.sprites, ikemenSprite{group, number, picture})
		shofs = xofs
	}
	return sheet
}

// ikemenReadV1 is Sprite.read plus readPcxHeader for a v1 sprite.
func ikemenReadV1(data []byte, offset, datasize, nextSubheader, ps int, prev *ikemenV1Sprite, isFirst bool, s *ikemenV1Sprite, nextPalette *int) error {
	paletteSame := ps != 0 && prev != nil
	if offset+128 > len(data) {
		return fmt.Errorf("pcx header past the end")
	}
	if data[offset+3] != 8 {
		return fmt.Errorf("invalid PCX color depth %d", data[offset+3])
	}
	encoding := data[offset+2]
	rect := [4]int{u16(data, offset+4), u16(data, offset+6), u16(data, offset+8), u16(data, offset+10)}
	bpl := u16(data, offset+66)
	s.w = (rect[2] - rect[0] + 1) & 0xffff
	s.h = (rect[3] - rect[1] + 1) & 0xffff
	rle := 0
	if encoding == 1 {
		rle = bpl
	}
	pcxDataStart := offset + 128
	var px []byte
	var paletteOffset int
	if isFirst {
		if nextSubheader > offset {
			datasize = nextSubheader - offset
		}
		rleSize := max(datasize-128, 0)
		if pcxDataStart+rleSize > len(data) {
			return fmt.Errorf("pixel data past the end")
		}
		px = data[pcxDataStart : pcxDataStart+rleSize]
		paletteOffset = offset + datasize - 768
	} else {
		blockEnd := offset + datasize
		if nextSubheader > offset {
			blockEnd = nextSubheader
		}
		if paletteSame {
			paletteOffset = blockEnd
		} else {
			paletteOffset = -1
			for pos := blockEnd - 769; pos >= pcxDataStart; pos-- {
				if pos >= len(data) {
					return fmt.Errorf("palette scan past the end")
				}
				if data[pos] == 0x0C {
					paletteOffset = pos
					break
				}
			}
			if paletteOffset < 0 {
				paletteOffset = blockEnd - 769
			}
		}
		rleSize := max(paletteOffset-pcxDataStart, 0)
		if pcxDataStart+rleSize > len(data) {
			return fmt.Errorf("pixel data past the end")
		}
		px = data[pcxDataStart : pcxDataStart+rleSize]
	}
	if paletteSame {
		s.palette, s.hasPal, s.outside = prev.palette, prev.hasPal, prev.outside
		s.paletteID = prev.paletteID
	} else {
		s.paletteID = *nextPalette
		*nextPalette++
		at := paletteOffset
		if !isFirst {
			at++
		}
		if at < 0 || at+768 > len(data) {
			return fmt.Errorf("palette past the end")
		}
		s.outside = at < pcxDataStart
		s.palette = make([]color.RGBA, 256)
		for i := range s.palette {
			a := byte(255)
			if i == 0 {
				a = 0
			}
			s.palette[i] = color.RGBA{data[at+i*3], data[at+i*3+1], data[at+i*3+2], a}
		}
		s.hasPal = true
	}
	s.indices = ikemenRlePcxDecode(px, rle, s.w, s.h)
	return nil
}

// ikemenRlePcxDecode is Sprite.RlePcxDecode.
func ikemenRlePcxDecode(rle []byte, bpl, w, h int) []byte {
	if len(rle) == 0 || bpl <= 0 {
		return rle
	}
	p := make([]byte, w*h)
	i, j, k := 0, 0, 0
	for j < len(p) {
		n, d := 1, rle[i]
		if i < len(rle)-1 {
			i++
		}
		if d >= 0xc0 {
			n = int(d & 0x3f)
			d = rle[i]
			if i < len(rle)-1 {
				i++
			}
		}
		if n == 0 && i >= len(rle)-1 {
			break
		}
		for ; n > 0; n-- {
			if k < w && j < len(p) {
				p[j] = d
				j++
			}
			k++
			if k == bpl {
				k = 0
				n = 1
			}
		}
	}
	return p
}

func readIkemenV2(data []byte) ikemenSheet {
	var sheet ikemenSheet
	forced := data[13] == 0 // Version[2] == 0 in Ikemen GO's order
	spriteCount := u32(data, 40)
	firstSprite := u32(data, 36)
	firstPalette := u32(data, 44)
	paletteCount := u32(data, 48)
	lofs := u32(data, 52)
	tofs := u32(data, 60)

	// loadPalettes: banks by physical index, a repeated key gives the later bank the first one's colours
	banks := make([][]color.RGBA, paletteCount)
	unique := map[[2]int]int{}
	for i := 0; i < paletteCount; i++ {
		at := firstPalette + i*16
		if at+16 > len(data) {
			sheet.err = fmt.Errorf("palette %d: header past the end", i)
			return sheet
		}
		key := [2]int{u16(data, at), u16(data, at+2)}
		link := u16(data, at+6)
		ofs := u32(data, at+8)
		size := u32(data, at+12)
		var pal []color.RGBA
		if old, ok := unique[key]; ok {
			pal = banks[old]
			unique[key] = old
			banks[i] = pal
			continue
		} else if size == 0 {
			// Get(link): a link that is not an earlier bank gives the first bank
			if link < i {
				pal = banks[link]
			} else if i > 0 {
				pal = banks[0]
			}
			unique[key] = link
		} else {
			start := lofs + ofs
			if start+size > len(data) {
				sheet.err = fmt.Errorf("palette %d: colours past the end", i)
				return sheet
			}
			pal = ikemenReadPalette(data[start:start+size], forced)
			unique[key] = i
		}
		banks[i] = pal
	}

	list := make([]ikemenPicture, 0, spriteCount)
	for i := 0; i < spriteCount; i++ {
		at := firstSprite + i*28
		if at+28 > len(data) {
			sheet.err = fmt.Errorf("sprite %d: header past the end", i)
			return sheet
		}
		group, number := u16(data, at), u16(data, at+2)
		w, h := u16(data, at+4), u16(data, at+6)
		picture := ikemenPicture{w: w, h: h, axisX: int(int16(u16(data, at+8))), axisY: int(int16(u16(data, at+10))), linkedFrom: -1}
		link := u16(data, at+12)
		format, depth := int(data[at+14]), int(data[at+15])
		ofs := u32(data, at+16)
		size := u32(data, at+20)
		palidx := u16(data, at+24)
		if u16(data, at+26)&1 == 0 {
			ofs += lofs
		} else {
			ofs += tofs
		}
		if size == 0 {
			if link < i {
				source := list[link]
				picture.w, picture.h = source.w, source.h
				picture.linkedFrom = link
				// the sprite keeps its own palette index; an indexed source is drawn with it
				picture.pixels = source.pixels
				picture.indices = source.indices
			}
		} else {
			if ofs+size > len(data) {
				sheet.err = fmt.Errorf("sprite %d (group %d, image %d): data past the end", i, group, number)
				return sheet
			}
			img, err := DecodeV2Sprite(format, w, h, depth, data[ofs:ofs+size])
			if err != nil {
				sheet.err = fmt.Errorf("sprite %d (group %d, image %d): %w", i, group, number, err)
				return sheet
			}
			picture.w, picture.h = img.Width, img.Height
			if img.BytesPerPixel == 1 {
				picture.indices = img.Pixels
			} else {
				for k := 0; k < len(img.Pixels); k += img.BytesPerPixel {
					a := byte(255)
					if img.BytesPerPixel == 4 {
						a = img.Pixels[k+3]
					}
					picture.pixels = append(picture.pixels, color.RGBA{img.Pixels[k], img.Pixels[k+1], img.Pixels[k+2], a})
				}
			}
		}
		if picture.indices != nil {
			// PaletteList.Get: an index out of range gives the first palette
			if palidx < len(banks) {
				picture.palette = banks[palidx]
			} else if len(banks) > 0 {
				picture.palette = banks[0]
			}
		}
		list = append(list, picture)
		sheet.sprites = append(sheet.sprites, ikemenSprite{group, number, picture})
	}
	return sheet
}

// ikemenReadPalette is Sff.ReadPalette: 16 to 256 entries, padded with zeros,
// alpha forced (index 0 clear, the rest opaque) in a sheet of version 2.0.0.0.
func ikemenReadPalette(raw []byte, forced bool) []color.RGBA {
	count := len(raw) / 4
	depth := 1
	for depth < count {
		depth *= 2
	}
	depth = min(max(depth, 16), 256)
	pal := make([]color.RGBA, depth)
	for i := range pal {
		var c color.RGBA
		if i < min(count, len(pal)) {
			c = color.RGBA{raw[i*4], raw[i*4+1], raw[i*4+2], raw[i*4+3]}
		}
		if forced {
			c.A = 255
			if i == 0 {
				c.A = 0
			}
		}
		pal[i] = c
	}
	return pal
}
