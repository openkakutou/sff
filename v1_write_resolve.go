package sff

import (
	"bytes"
	"encoding/binary"
)

// v1WriteView is what Ikemen GO draws for a sprite of the write-side slice:
// its PCX stream and the 768-byte palette block it draws with.
type v1WriteView struct {
	stream, pal []byte
	ok          bool
}

// sameAs tells whether two views draw the same pixels with the same palette.
// Streams that differ in bytes are compared as they decode: a stream with or
// without the 0x0C marker that ends it draws the same.
func (v v1WriteView) sameAs(other v1WriteView) bool {
	if !v.ok || !other.ok || !bytes.Equal(v.pal, other.pal) {
		return false
	}
	if bytes.Equal(v.stream, other.stream) {
		return true
	}
	return bytes.Equal(v1DecodeStream(v.stream), v1DecodeStream(other.stream))
}

// v1WriteResolver resolves the sprites of a write-side slice the way Ikemen
// GO reads the file SerializeV1 would write from them. What a sprite draws
// depends on the sprites before it only, so sprites are resolved in table
// order; after a sprite is changed, resolve is called for it again before a
// later one.
type v1WriteResolver struct {
	sprites []V1WriteSprite
	views   []v1WriteView
	// before[k] is the last sprite with bytes before k, -1 when none
	before []int
	// next is how many sprites resolveUpTo has resolved
	next int
}

func newV1WriteResolver(sprites []V1WriteSprite) *v1WriteResolver {
	return &v1WriteResolver{sprites: sprites, views: make([]v1WriteView, len(sprites)), before: make([]int, len(sprites))}
}

func (r *v1WriteResolver) resolveUpTo(k int) {
	for r.next < k {
		r.resolve(r.next)
	}
}

// resolve returns what sprite k draws, every sprite before it being resolved.
func (r *v1WriteResolver) resolve(k int) v1WriteView {
	r.before[k] = -1
	if k > 0 {
		r.before[k] = r.before[k-1]
		if len(r.sprites[k-1].PixelData) > 0 {
			r.before[k] = k - 1
		}
	}
	r.views[k] = r.view(k)
	r.next = max(r.next, k+1)
	return r.views[k]
}

func (r *v1WriteResolver) view(k int) v1WriteView {
	s := r.sprites[k]
	if len(s.PixelData) == 0 {
		if s.LinkedIndex >= 0 && s.LinkedIndex < k {
			return r.views[s.LinkedIndex]
		}
		return v1WriteView{}
	}
	prev := r.before[k]
	first := prev < 0 || s.Group == 0 && s.Image == 0
	if s.SharedPalette && prev >= 0 {
		return v1WriteView{stream: s.PixelData, pal: r.views[prev].pal, ok: r.views[prev].ok}
	}
	if !s.SharedPalette {
		return v1WriteView{stream: s.PixelData, pal: s.Palette, ok: len(s.Palette) == V1PaletteBlockSize}
	}
	// the first sprite shares nothing: its palette is the last bytes of its own
	if first && len(s.PixelData) >= pcxHeaderSize+V1PaletteBlockSize {
		cut := len(s.PixelData) - V1PaletteBlockSize
		return v1WriteView{stream: s.PixelData[:cut], pal: s.PixelData[cut:], ok: true}
	}
	return v1WriteView{}
}

// v1DecodeStream reads a PCX stream the way Ikemen GO's readPcxHeader and
// RlePcxDecode do: the size from the header, rows of the stored line length.
func v1DecodeStream(stream []byte) []byte {
	if len(stream) <= pcxHeaderSize {
		return nil
	}
	width := (int(binary.LittleEndian.Uint16(stream[8:])) - int(binary.LittleEndian.Uint16(stream[4:])) + 1) & 0xffff
	height := (int(binary.LittleEndian.Uint16(stream[10:])) - int(binary.LittleEndian.Uint16(stream[6:])) + 1) & 0xffff
	line := int(binary.LittleEndian.Uint16(stream[66:]))
	rle := stream[pcxHeaderSize:]
	if stream[2] != 1 || line <= 0 {
		return rle
	}
	pixels := make([]byte, width*height)
	i, j, k := 0, 0, 0
	for j < len(pixels) {
		n, value := 1, rle[i]
		if i < len(rle)-1 {
			i++
		}
		if value >= 0xc0 {
			n = int(value & 0x3f)
			value = rle[i]
			if i < len(rle)-1 {
				i++
			}
		}
		if n == 0 && i >= len(rle)-1 {
			break
		}
		for ; n > 0; n-- {
			if k < width && j < len(pixels) {
				pixels[j] = value
				j++
			}
			k++
			if k == line {
				k = 0
				n = 1
			}
		}
	}
	return pixels
}

// v1NeedsMarker tells whether SerializeV1 writes the 0x0C marker before the
// palette of s: it does unless the pixel data ends with it already.
func v1NeedsMarker(s V1WriteSprite) bool {
	n := len(s.PixelData)
	return !s.SharedPalette && n > 0 && s.PixelData[n-1] != v1PaletteMarker
}

// v1Length is the subheader Length SerializeV1 writes for s: nothing for a
// sprite without pixel data, otherwise the pixel data and, when the sprite
// owns its palette, the marker and the 768-byte block.
func v1Length(s V1WriteSprite) int {
	n := len(s.PixelData)
	if n == 0 || s.SharedPalette {
		return n
	}
	n += V1PaletteBlockSize
	if v1NeedsMarker(s) {
		n++
	}
	return n
}
