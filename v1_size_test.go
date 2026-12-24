package sff

import (
	"bytes"
	"io"
	"testing"
)

// countingReader counts the bytes read through it.
type countingReader struct {
	io.ReaderAt
	read int
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.ReaderAt.ReadAt(p, off)
	c.read += n
	return n, err
}

// v1OneSprite is a v1 file of one sprite holding pcx, the 0x0C marker and its
// palette block, as Ikemen GO looks for them.
func v1OneSprite(t *testing.T, pcx []byte) []byte {
	t.Helper()
	blob := append(bytes.Clone(pcx), 0x0C)
	blob = append(blob, v1TestPalette()...)
	file := buildV1File(t, 1, 1, false, []v1SubfileSpec{{group: 3, image: 4, length: uint32(len(blob)), pixelDataLen: len(blob)}})
	copy(file[len(file)-len(blob):], blob)
	return file
}

// v1SecondSprite is a v1 file whose first sprite is a good image and whose
// second, (3,4), holds pcx, the marker and a palette block: the first sprite
// of a sheet is read apart by Ikemen GO (its stream runs to the end of its
// bytes), so what a bad image does is seen on a later one.
func v1SecondSprite(t *testing.T, pcx []byte) []byte {
	t.Helper()
	second := append(bytes.Clone(pcx), 0x0C)
	second = append(second, v1TestPalette()...)
	return rawV1Sheet([]rawV1{
		{group: 0, image: 0, data: oracleOwn(t, 4, 3, 0, 5, 1)},
		{group: 3, image: 4, data: second},
	})
}

// A v1 sheet's table has no sizes: Load takes them from each image's 128-byte
// header, without reading the image itself.
func TestLoad_V1_ReadsTheSizesWithoutTheImages(t *testing.T) {
	pixels := make([]byte, 300*200)
	for i := range pixels {
		pixels[i] = byte(i % 191)
	}
	data := v1OneSprite(t, mustEncodePCX(t, &PCXImage{Width: 300, Height: 200, Pixels: pixels}))
	r := &countingReader{ReaderAt: bytes.NewReader(data)}
	groups, err := Load(r)
	if err != nil {
		t.Fatal(err)
	}
	if s := groups[0].Sprites[0]; s.Width != 300 || s.Height != 200 {
		t.Errorf("size = %dx%d, want 300x200", s.Width, s.Height)
	}
	if r.read > 2048 {
		t.Errorf("Load read %d of the file's %d bytes, want its headers only", r.read, len(data))
	}
}

// An image Ikemen GO never finishes to decode (its data ends on an empty run)
// is reported by the sprite that shows it, not by the whole sheet.
func TestLoad_V1_ImageThatCannotBeDecoded_IsReportedWhenItIsResolved(t *testing.T) {
	data := v1SecondSprite(t, append(buildPCXHeader(1, 8, 0, 0, 3, 3, 1, 4), 0xC0, 0xC0))
	groups, err := Load(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var found bool
	for _, g := range groups {
		for _, s := range g.Sprites {
			if s.Group == 3 && s.Image == 4 {
				found = true
				if s.Width != 4 || s.Height != 4 {
					t.Errorf("size = %dx%d, want 4x4", s.Width, s.Height)
				}
			}
		}
	}
	if !found {
		t.Fatal("sprite (3,4) is not in the sheet")
	}
	if _, _, _, err := ResolveSpritePixels(bytes.NewReader(data), 3, 4, nil); err == nil {
		t.Error("ResolveSpritePixels gave no error for an image that cannot be decoded")
	}
}

// What the header or the file's length shows is still refused by Load.
func TestLoad_V1_BadHeaderOrMissingData_IsStillRefused(t *testing.T) {
	good := v1OneSprite(t, mustEncodePCX(t, &PCXImage{Width: 40, Height: 40, Pixels: make([]byte, 1600)}))
	for name, data := range map[string][]byte{
		"4 bits per pixel":  v1OneSprite(t, append(buildPCXHeader(1, 4, 0, 0, 3, 3, 1, 4), 1, 2)),
		"inverted bounds":   v1OneSprite(t, append(buildPCXHeader(1, 8, 9, 0, 3, 3, 1, 4), 1, 2)),
		"no image data":     v1SecondSprite(t, buildPCXHeader(1, 8, 0, 0, 3, 3, 1, 4)),
		"header cut":        v1OneSprite(t, make([]byte, 60)),
		"file cut in image": good[:len(good)-800],
	} {
		if _, err := Load(bytes.NewReader(data)); err == nil {
			t.Errorf("%s: Load gave no error", name)
		}
	}
}
