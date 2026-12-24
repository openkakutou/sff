package sff

import (
	"errors"
	"fmt"
)

// This file holds the v1 sprite-table editing API: AddV1Sprite,
// ReplaceV1Sprite and RemoveV1Sprite. They operate on the write-side
// []V1WriteSprite slice SerializeV1 consumes, not on a parsed
// V1SpriteTable — see
// .vibe/decisions/021-sprite-table-editing-api-shape.md.
//
// Aliasing contract (all three): the returned slice always has a fresh
// backing array and the input slice is never modified. The byte slices a
// V1WriteSprite holds (PixelData, Palette) are shared by reference between
// the input and the result, never copied or mutated; callers must not
// modify them in place afterwards.
//
// The slice's linking semantics are the ones Ikemen GO applies to the file
// SerializeV1 writes from it (see
// .vibe/decisions/028-v1-reader-follows-ikemen-go-image-go.md): a sprite
// without PixelData draws the pixels and the palette of the earlier sprite
// LinkedIndex names; one with PixelData draws them, LinkedIndex being no
// part of its picture; one that shares its palette takes the palette of the
// last sprite with PixelData before it, and the first sprite and sprite
// (0,0) read their palette apart (the last 768 bytes of their own bytes).

// v1RequestedPixels returns the PCX bytes sprite k is meant to draw: its own
// PixelData, or, when empty, those of its LinkedIndex target, followed the
// same way. It fails when a link is out of range, points at its own sprite,
// or the chain among empty sprites never reaches pixel data (a cycle).
func v1RequestedPixels(sprites []V1WriteSprite, k int) ([]byte, error) {
	j := k
	for range len(sprites) + 1 {
		if len(sprites[j].PixelData) > 0 {
			return sprites[j].PixelData, nil
		}
		link := sprites[j].LinkedIndex
		if link < 0 || link >= len(sprites) {
			return nil, fmt.Errorf("sff: v1: sprite %d links to out-of-range index %d (have %d sprites)", j, link, len(sprites))
		}
		if link == j {
			return nil, fmt.Errorf("sff: v1: sprite %d has no pixel data and links to itself", j)
		}
		j = link
	}
	return nil, fmt.Errorf("sff: v1: sprite %d has no pixel data and its link chain never reaches any", k)
}

func findV1Sprite(sprites []V1WriteSprite, group, image int) int {
	for i, s := range sprites {
		if s.Group == group && s.Image == image {
			return i
		}
	}
	return -1
}

// AddV1Sprite returns a copy of sprites with s appended at the end, so
// every existing LinkedIndex stays valid. It rejects what SerializeV1
// would reject (a non-shared sprite without a 768-byte Palette, a link
// that is out of range, self-referencing or never reaching pixel data) and a
// (Group, Image) key already present.
func AddV1Sprite(sprites []V1WriteSprite, s V1WriteSprite) ([]V1WriteSprite, error) {
	if findV1Sprite(sprites, s.Group, s.Image) >= 0 {
		return nil, fmt.Errorf("sff: v1: sprite (group %d, image %d) already exists", s.Group, s.Image)
	}
	if len(s.PixelData) > 0 && !s.SharedPalette && len(s.Palette) != V1PaletteBlockSize {
		return nil, fmt.Errorf("sff: v1: sprite does not share a palette and needs its own %d-byte Palette, got %d bytes", V1PaletteBlockSize, len(s.Palette))
	}
	out := make([]V1WriteSprite, len(sprites), len(sprites)+1)
	copy(out, sprites)
	out = append(out, s)
	if _, err := v1RequestedPixels(out, len(sprites)); err != nil {
		return nil, err
	}
	return out, nil
}

// ReplaceV1Sprite returns a copy of sprites in which the sprite at (group,
// image) draws pixelData (non-empty PCX bytes) instead. A sprite that was
// linked becomes an owner of its own pixels (LinkedIndex reset to 0, which
// is "no link" for readers). palette, when non-nil, must be 768 bytes and
// replaces the sprite's own palette block; it is rejected for a sprite
// with SharedPalette true, which has none. Axis and key are kept.
//
// Dependents of the replaced sprite are not touched: they keep following
// it, so they now draw the new pixels, and sprites sharing its palette get
// the new palette. It fails if no sprite has that key.
func ReplaceV1Sprite(sprites []V1WriteSprite, group, image int, pixelData, palette []byte) ([]V1WriteSprite, error) {
	i := findV1Sprite(sprites, group, image)
	if i < 0 {
		return nil, fmt.Errorf("sff: v1: sprite (group %d, image %d) not found", group, image)
	}
	if len(pixelData) == 0 {
		return nil, errors.New("sff: v1: replacement pixel data is empty")
	}
	s := sprites[i]
	if palette != nil {
		if s.SharedPalette {
			return nil, fmt.Errorf("sff: v1: sprite (group %d, image %d) shares its palette and cannot take its own", group, image)
		}
		if len(palette) != V1PaletteBlockSize {
			return nil, fmt.Errorf("sff: v1: replacement palette must be %d bytes, got %d", V1PaletteBlockSize, len(palette))
		}
		s.Palette = palette
	}
	s.PixelData = pixelData
	s.LinkedIndex = 0
	out := make([]V1WriteSprite, len(sprites))
	copy(out, sprites)
	out[i] = s
	return out, nil
}

// RemoveV1Sprite returns a copy of sprites without the sprite at (group,
// image), repairing every sprite that depended on it so each remaining
// sprite still draws exactly the pixels and the palette it did before, as
// Ikemen GO reads them:
//
//   - links are renumbered for the shifted indices;
//   - a sprite whose picture changed (it linked to the removed sprite, or
//     shared the palette of a sprite that was before it) is given its palette
//     as a block of its own, and when its pixels changed too, a link to the
//     sprite before it when that draws the same, or a copy of the pixels.
//
// It fails if no sprite has that key, or if a remaining sprite cannot be
// kept. A sprite with an invalid link does not make it fail: that sprite
// keeps its invalid link (renumbered, or out of range when it pointed at the
// removed sprite), so SerializeV1 still refuses the result.
func RemoveV1Sprite(sprites []V1WriteSprite, group, image int) ([]V1WriteSprite, error) {
	r := findV1Sprite(sprites, group, image)
	if r < 0 {
		return nil, fmt.Errorf("sff: v1: sprite (group %d, image %d) not found", group, image)
	}
	before := newV1WriteResolver(sprites)
	before.resolveUpTo(len(sprites))
	out := make([]V1WriteSprite, 0, len(sprites)-1)
	oldOf := make([]int, 0, len(sprites)-1)
	for k, s := range sprites {
		if k == r {
			continue
		}
		if s.LinkedIndex > r {
			s.LinkedIndex--
		} else if s.LinkedIndex == r {
			s.LinkedIndex = len(sprites)
		}
		out = append(out, s)
		oldOf = append(oldOf, k)
	}
	resolver := newV1WriteResolver(out)
	for j := range out {
		got := resolver.resolve(j)
		want := before.views[oldOf[j]]
		if !want.ok && len(out[j].PixelData) == 0 {
			// a link to a later sprite draws nothing yet, but SerializeV1 writes it as a copy of the
			// target: that is the picture to keep
			if _, err := v1RequestedPixels(sprites, oldOf[j]); err == nil {
				want = before.views[v1WriteTarget(sprites, oldOf[j])]
			}
		}
		if !want.ok || got.sameAs(want) {
			continue
		}
		if err := repairV1Sprite(out, resolver, j, want); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// repairV1Sprite makes sprite j draw want again: with a link to the sprite
// before it when it has no bytes and that draws the same, otherwise with a
// copy of the stream and the palette block it drew with.
func repairV1Sprite(sprites []V1WriteSprite, resolver *v1WriteResolver, j int, want v1WriteView) error {
	original := sprites[j]
	var candidates []V1WriteSprite
	if len(original.PixelData) == 0 && j > 0 {
		linked := original
		linked.LinkedIndex = j - 1
		candidates = append(candidates, linked)
	}
	copied := original
	copied.PixelData, copied.LinkedIndex = want.stream, 0
	copied.SharedPalette, copied.Palette = false, want.pal
	candidates = append(candidates, copied)
	for _, c := range candidates {
		sprites[j] = c
		if resolver.resolve(j).sameAs(want) {
			return nil
		}
	}
	sprites[j] = original
	resolver.resolve(j)
	return fmt.Errorf("sff: v1: cannot preserve sprite (group %d, image %d) after the removal", original.Group, original.Image)
}
