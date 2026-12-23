package sff

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// slowStraightRGBA is the definition the fast paths must agree with.
func slowStraightRGBA(img image.Image) []byte {
	bounds := img.Bounds()
	var pixels []byte
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			pixels = append(pixels, c.R, c.G, c.B, c.A)
		}
	}
	return pixels
}

func fillBytes(pix []byte) {
	for i := range pix {
		pix[i] = byte(i*37 + i/7)
	}
}

func TestStraightRGBA_EveryImageKind_GivesTheStoredStraightPixels(t *testing.T) {
	size := image.Rect(0, 0, 9, 5)
	nrgba := image.NewNRGBA(size)
	fillBytes(nrgba.Pix)
	opaque := image.NewRGBA(size)
	fillBytes(opaque.Pix)
	for i := 3; i < len(opaque.Pix); i += 4 {
		opaque.Pix[i] = 0xff
	}
	premultiplied := image.NewRGBA(size)
	for i := 0; i < len(premultiplied.Pix); i += 4 {
		copy(premultiplied.Pix[i:], []byte{40, 20, 10, 80})
	}
	paletted := image.NewPaletted(size, color.Palette{color.NRGBA{R: 9, G: 8, B: 7, A: 0}, color.NRGBA{R: 1, G: 2, B: 3, A: 128}})
	paletted.Pix[4] = 1

	images := map[string]image.Image{
		"straight":              nrgba,
		"part of a wider image": nrgba.SubImage(image.Rect(2, 1, 7, 4)),
		"opaque":                opaque,
		"part of an opaque one": opaque.SubImage(image.Rect(2, 1, 7, 4)),
		"premultiplied":         premultiplied,
		"indexed":               paletted,
	}
	for name, img := range images {
		got := straightRGBA(img, img.Bounds().Dx(), img.Bounds().Dy())
		if !bytes.Equal(got, slowStraightRGBA(img)) {
			t.Errorf("%s: straightRGBA differs from the pixel by pixel reading", name)
		}
	}
}

// A stage of 15 million pixels spent most of its opening on one allocation
// per pixel here.
func TestStraightRGBA_DecodedPNGKinds_AllocateNothingPerPixel(t *testing.T) {
	size := image.Rect(0, 0, 64, 64)
	opaque := image.NewRGBA(size)
	for i := range opaque.Pix {
		opaque.Pix[i] = 0xff
	}
	images := map[string]image.Image{
		"straight": image.NewNRGBA(size),
		"opaque":   opaque,
	}
	for name, img := range images {
		allocs := testing.AllocsPerRun(5, func() { straightRGBA(img, 64, 64) })
		if allocs > 1 {
			t.Errorf("%s: %v allocations for one image, want 1 at most", name, allocs)
		}
	}
}

func BenchmarkStraightRGBA(b *testing.B) {
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	fillBytes(img.Pix)
	for b.Loop() {
		straightRGBA(img, 1024, 1024)
	}
}
