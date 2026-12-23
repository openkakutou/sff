package sff

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

// V2Image is a decoded .sff v2 sprite: its pixel dimensions and a row-major
// pixel buffer.
//
// For indexed pixel data (V2FormatRaw, V2FormatRLE8, V2FormatPNG8),
// BytesPerPixel is 1 and each byte in Pixels is a palette index — no
// RGB/palette resolution performed, mirroring PCXImage. For direct-color
// pixel data (V2FormatPNG24, V2FormatPNG32), BytesPerPixel is 3 (RGB) or 4
// (RGBA, straight alpha); V2FormatPNG32 is always 4, V2FormatPNG24 is 3 for
// an opaque PNG and 4 when the PNG carries alpha, as Ikemen GO keeps it.
// Each pixel's color channels are stored directly, since no palette is
// involved for those formats.
type V2Image struct {
	// Width is the image width in pixels.
	Width int
	// Height is the image height in pixels.
	Height int
	// BytesPerPixel is the number of bytes each pixel occupies in Pixels:
	// 1 for indexed data, 3 for RGB, 4 for RGBA.
	BytesPerPixel int
	// Pixels is the row-major pixel buffer, of length
	// Width*Height*BytesPerPixel.
	Pixels []byte
}

// DecodeV2Sprite decodes a .sff v2 sprite's stored pixel data into a pure
// pixel buffer. format is the sprite table entry's Format code
// (V2Format* constant); width, height, and colorDepth are the entry's own
// declared dimensions and color depth, since not every encoding
// self-describes them the way PCX/PNG headers do.
//
// Only V2FormatRaw (uncompressed indexed data), V2FormatRLE8, V2FormatRLE5,
// V2FormatLZ5, and the PNG formats (V2FormatPNG8/24/32, decoded via the
// standard library) are supported. Any other format code returns a
// descriptive error rather than panicking or silently misinterpreting the
// data; see .vibe/decisions/006-sff-v2-pixel-decode-shape-and-scope.md and,
// for V2FormatRLE5 specifically, .vibe/decisions/014-v2-rle5-decode-and-encode-implemented-without-a-real-fixture.md.
func DecodeV2Sprite(format, width, height, colorDepth int, data []byte) (*V2Image, error) {
	switch format {
	case V2FormatRaw:
		return decodeV2Raw(width, height, colorDepth, data)
	case V2FormatRLE8:
		return decodeV2RLE8(width, height, colorDepth, data)
	case V2FormatRLE5:
		return decodeV2RLE5(width, height, colorDepth, data)
	case V2FormatLZ5:
		return decodeV2LZ5(width, height, colorDepth, data)
	case V2FormatPNG8, V2FormatPNG24, V2FormatPNG32:
		return decodeV2PNG(format, width, height, data)
	default:
		return nil, fmt.Errorf("sff: v2 sprite: unsupported pixel format %d", format)
	}
}

// decodeV2Raw decodes V2FormatRaw pixel data: literal, uncompressed
// palette-index bytes, one per pixel, row-major, with no encoding of its
// own.
func decodeV2Raw(width, height, colorDepth int, data []byte) (*V2Image, error) {
	if colorDepth != 8 {
		return nil, fmt.Errorf("sff: v2 sprite: unsupported color depth %d for raw format, only 8 is supported", colorDepth)
	}
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("sff: v2 sprite: invalid dimensions %dx%d for raw format", width, height)
	}

	if err := checkSpriteDimensions(width, height); err != nil {
		return nil, err
	}
	want := width * height
	if len(data) != want {
		return nil, fmt.Errorf("sff: v2 sprite: raw pixel data length %d does not match declared %dx%d size (%d bytes)", len(data), width, height, want)
	}

	pixels := make([]byte, want)
	copy(pixels, data)
	return &V2Image{Width: width, Height: height, BytesPerPixel: 1, Pixels: pixels}, nil
}

// decodeV2RLE8 decodes V2FormatRLE8 pixel data: a run-length-compressed
// stream of palette-index bytes. On disk it starts with a 4-byte
// little-endian declared decompressed length, which this decoder skips
// without validating — real files are not always reliable about its value
// (empirically observed against sff-extractor, the reference project this
// algorithm is ported from), so the declared width/height are trusted
// instead, matching decodeV2Raw's own source of truth.
//
// The control stream that follows is a sequence of bytes: one whose top two
// bits are 0b01 (mask 0xc0, value 0x40) is a run marker — its low 6 bits
// give a repeat count, and the byte right after it is the palette index
// repeated that many times. Any other byte is a single literal palette
// index. Decoding stops as soon as enough pixels have been produced to
// fill the declared image size; trailing input bytes, if any, are ignored,
// matching the real engine's own decoder (Ikemen-GO's Rle8Decode stops once
// its output buffer is full).
func decodeV2RLE8(width, height, colorDepth int, data []byte) (*V2Image, error) {
	if colorDepth != 8 {
		return nil, fmt.Errorf("sff: v2 sprite: unsupported color depth %d for RLE8 format, only 8 is supported", colorDepth)
	}
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("sff: v2 sprite: invalid dimensions %dx%d for RLE8 format", width, height)
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("sff: v2 sprite: RLE8 pixel data too short (%d bytes, need at least 4 for the length prefix)", len(data))
	}

	if err := checkSpriteDimensions(width, height); err != nil {
		return nil, err
	}
	want := width * height
	pixels := make([]byte, want)
	stream := data[4:]

	pos, i := 0, 0
	for pos < want {
		if i >= len(stream) {
			return nil, fmt.Errorf("sff: v2 sprite: RLE8 pixel data ends before filling declared %dx%d size (decoded %d of %d pixels)", width, height, pos, want)
		}
		b := stream[i]
		i++

		run := 1
		if b&0xc0 == 0x40 {
			run = int(b & 0x3f)
			if i >= len(stream) {
				return nil, fmt.Errorf("sff: v2 sprite: RLE8 data ends mid-run (missing run byte)")
			}
			b = stream[i]
			i++
		}

		if pos+run > want {
			return nil, fmt.Errorf("sff: v2 sprite: RLE8 run of %d pixels at position %d overruns declared %dx%d image size", run, pos, width, height)
		}
		for k := 0; k < run; k++ {
			pixels[pos] = b
			pos++
		}
	}

	return &V2Image{Width: width, Height: height, BytesPerPixel: 1, Pixels: pixels}, nil
}

// decodeV2RLE5 decodes V2FormatRLE5 pixel data: a run-length-compressed
// stream of palette-index bytes organized into "blocks", ported from
// Ikemen-GO's Rle5Decode (src/image.go) — the authoritative reference
// character's own backlog (item 030, never migrated into this repo) had
// already identified for this format, since sff-extractor (the reference
// project every other format in this package is cross-checked against) has
// no RLE5 support at all. Unlike every other format this package decodes,
// this port has never been validated against a real on-disk file: a scan
// of a ~562-file real-character corpus found zero sprites using format
// code 3 (see
// .vibe/decisions/014-v2-rle5-decode-and-encode-implemented-without-a-real-fixture.md
// for the deliberate decision to implement it anyway, hand-traced against
// the reference algorithm and validated only by round-tripping through
// encodeV2RLE5). If a real RLE5-encoded file ever turns up, it belongs as
// a new testdata fixture validating this decoder for real.
//
// Like decodeV2RLE8/decodeV2LZ5, it starts with a 4-byte little-endian
// declared decompressed length, skipped without validation (decodeV2RLE8's
// doc comment explains why), followed by the actual compressed stream.
//
// The stream is a sequence of blocks, each describing one or more
// same-value pixel runs:
//   - byte 1 ("rl"): the block's first run's repeat count, minus 1 (0-255,
//     so 1-256 repeats)
//   - byte 2 ("dl"): its low 7 bits count how many more runs follow this
//     block's first one; its top bit, if set, means a third byte supplies
//     the first run's palette index — if clear, the first run's index is 0
//     (the common case: most runs in a real sprite would be the
//     transparent index)
//   - byte 3 (only present when byte 2's top bit is set): the first run's
//     palette index, used exactly as read — unlike every subsequent run's
//     own index byte in this same block, it is not masked to 5 bits,
//     matching the reference exactly (an asymmetry in the original
//     algorithm, not a choice made here)
//   - each of the following (byte 2 & 0x7f) runs is one more byte: its top
//     3 bits (value+1) are the repeat count, its bottom 5 bits the
//     palette index
//
// Unlike the reference, which tolerates running out of input by clamping
// its read cursor to the last valid byte and stops writing once the
// output buffer is full without reporting it, this port treats both as a
// descriptive error instead — matching decodeV2RLE8/decodeV2LZ5's own
// error-handling contract for the same "malformed compressed data" class
// of problem; see .vibe/decisions/009-v2-lz5-decode-error-handling-diverges-from-reference.md.
//
// Like decodeV2LZ5, colorDepth is not validated: real RLE5 sprites, like
// real LZ5 ones, are expected to declare ColorDepth 5, not 8.
func decodeV2RLE5(width, height, colorDepth int, data []byte) (*V2Image, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("sff: v2 sprite: invalid dimensions %dx%d for RLE5 format", width, height)
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("sff: v2 sprite: RLE5 pixel data too short (%d bytes, need at least 4 for the length prefix)", len(data))
	}

	if err := checkSpriteDimensions(width, height); err != nil {
		return nil, err
	}
	want := width * height
	stream := data[4:]
	pixels := make([]byte, want)

	pos := 0
	next := func() (byte, error) {
		if pos >= len(stream) {
			return 0, fmt.Errorf("sff: v2 sprite: RLE5 data ends before filling declared %dx%d size", width, height)
		}
		b := stream[pos]
		pos++
		return b, nil
	}

	writeRun := func(j, run int, index byte) (int, error) {
		if j+run > want {
			return j, fmt.Errorf("sff: v2 sprite: RLE5 run of %d pixels at position %d overruns declared %dx%d image size", run, j, width, height)
		}
		for k := 0; k < run; k++ {
			pixels[j] = index
			j++
		}
		return j, nil
	}

	j := 0
	for j < want {
		rl, err := next()
		if err != nil {
			return nil, err
		}
		dl, err := next()
		if err != nil {
			return nil, fmt.Errorf("sff: v2 sprite: RLE5 data truncated mid block (run-count byte): %w", err)
		}

		var index byte
		if dl&0x80 != 0 {
			index, err = next()
			if err != nil {
				return nil, fmt.Errorf("sff: v2 sprite: RLE5 data truncated mid block (initial index byte): %w", err)
			}
		}

		j, err = writeRun(j, int(rl)+1, index)
		if err != nil {
			return nil, err
		}

		for extra := int(dl & 0x7f); extra > 0; extra-- {
			b, err := next()
			if err != nil {
				return nil, fmt.Errorf("sff: v2 sprite: RLE5 data truncated mid block (run byte): %w", err)
			}
			j, err = writeRun(j, int(b>>5)+1, b&0x1f)
			if err != nil {
				return nil, err
			}
		}
	}

	return &V2Image{Width: width, Height: height, BytesPerPixel: 1, Pixels: pixels}, nil
}

// decodeV2LZ5 decodes V2FormatLZ5 pixel data: a dictionary-based
// compressed stream of palette-index bytes, ported from decodeLZ5.mjs
// (sff-extractor) and cross-checked against Ikemen-GO's Lz5Decode — both
// implement the same algorithm. Like RLE8, it starts with a 4-byte
// little-endian declared decompressed length, skipped without validation
// (decodeV2RLE8's doc comment explains why), followed by the actual
// compressed stream.
//
// The stream is driven by control bytes: each control byte's 8 bits (read
// low bit first) each select one operation, either a literal run or a
// back-reference copy.
//
//   - Literal run: the operation byte's top 3 bits select the run length
//     (1-7) and its bottom 5 bits the repeated palette index — unless the
//     top 3 bits are all zero, in which case the run length instead comes
//     from the next byte (+8, for longer runs) and the operation byte
//     itself, unmasked, is the repeated index.
//   - Back-reference copy: the operation byte's bottom 6 bits give a
//     distance/length pair packed against 1-2 more bytes — unless those 6
//     bits are all zero, in which case a wider distance is built from the
//     operation byte and one more byte instead. Either way, the resulting
//     distance and length describe a copy from already-decoded output
//     earlier in the same buffer (allowing overlapping copies, the same
//     "repeat what was just written" trick RLE-family formats use for
//     runs).
//
// Unlike the reference decoders, which tolerate running out of input by
// clamping their read cursor to the last valid byte (silently reusing
// stale data) and let an over-long run stop writing once the output
// buffer is full without reporting it, this port treats both as a
// descriptive error instead — matching decodeV2RLE8's own error-handling
// contract for the same "malformed compressed data" class of problem; see
// .vibe/decisions/009-v2-lz5-decode-error-handling-diverges-from-reference.md.
//
// Unlike decodeV2Raw/decodeV2RLE8, colorDepth is not validated here: real
// LZ5 sprites (checked against a corpus of real characters) are declared
// with ColorDepth 5, not 8 — the field records the sprite's actual color
// count, not the pixel data's on-disk byte width, which for LZ5 is always
// one index byte per pixel regardless of declared depth. This also
// matches decodeLZ5.mjs, whose signature has no color-depth parameter at
// all.
func decodeV2LZ5(width, height, colorDepth int, data []byte) (*V2Image, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("sff: v2 sprite: invalid dimensions %dx%d for LZ5 format", width, height)
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("sff: v2 sprite: LZ5 pixel data too short (%d bytes, need at least 4 for the length prefix)", len(data))
	}

	if err := checkSpriteDimensions(width, height); err != nil {
		return nil, err
	}
	want := width * height
	stream := data[4:]
	pixels := make([]byte, want)

	pos := 0
	next := func() (byte, error) {
		if pos >= len(stream) {
			return 0, fmt.Errorf("sff: v2 sprite: LZ5 data ends before filling declared %dx%d size", width, height)
		}
		b := stream[pos]
		pos++
		return b, nil
	}

	var ct byte
	ctBits := 0
	var rb byte
	rbBits := 0

	j := 0
	for j < want {
		if ctBits == 0 {
			b, err := next()
			if err != nil {
				return nil, err
			}
			ct = b
			ctBits = 8
		}
		backRef := ct&(1<<uint(8-ctBits)) != 0
		ctBits--

		d, err := next()
		if err != nil {
			return nil, err
		}

		if backRef {
			var dist, run int
			if d&0x3f == 0 {
				d2, err := next()
				if err != nil {
					return nil, fmt.Errorf("sff: v2 sprite: LZ5 data truncated mid back-reference (distance byte): %w", err)
				}
				dist = (int(d)<<2 | int(d2)) + 1
				nb, err := next()
				if err != nil {
					return nil, fmt.Errorf("sff: v2 sprite: LZ5 data truncated mid back-reference (length byte): %w", err)
				}
				run = int(nb) + 2
			} else {
				rb |= (d & 0xc0) >> uint(rbBits)
				rbBits += 2
				run = int(d & 0x3f)
				if rbBits < 8 {
					d2, err := next()
					if err != nil {
						return nil, fmt.Errorf("sff: v2 sprite: LZ5 data truncated mid back-reference (distance byte): %w", err)
					}
					dist = int(d2) + 1
				} else {
					dist = int(rb) + 1
					rb, rbBits = 0, 0
				}
			}
			run++ // do-while semantics in the reference: decrement then check, so it always copies once more than the raw count.

			if dist <= 0 || dist > j {
				return nil, fmt.Errorf("sff: v2 sprite: LZ5 back-reference distance %d invalid at output position %d", dist, j)
			}
			if j+run > want {
				return nil, fmt.Errorf("sff: v2 sprite: LZ5 back-reference run of %d pixels at position %d overruns declared %dx%d image size", run, j, width, height)
			}
			for k := 0; k < run; k++ {
				pixels[j] = pixels[j-dist]
				j++
			}
		} else {
			var run int
			lit := d
			if d&0xe0 == 0 {
				nb, err := next()
				if err != nil {
					return nil, fmt.Errorf("sff: v2 sprite: LZ5 data truncated mid literal run (count byte): %w", err)
				}
				run = int(nb) + 8
			} else {
				run = int(d >> 5)
				lit = d & 0x1f
			}

			if j+run > want {
				return nil, fmt.Errorf("sff: v2 sprite: LZ5 literal run of %d pixels at position %d overruns declared %dx%d image size", run, j, width, height)
			}
			for k := 0; k < run; k++ {
				pixels[j] = lit
				j++
			}
		}
	}

	return &V2Image{Width: width, Height: height, BytesPerPixel: 1, Pixels: pixels}, nil
}

// decodeV2PNG decodes a PNG-encoded sprite (V2FormatPNG8/24/32) using the
// standard library's PNG decoder, then extracts a row-major byte buffer
// matching format's expected shape. Like decodeV2RLE8/decodeV2LZ5, on disk
// it starts with a 4-byte little-endian declared length before the actual
// PNG bytes, which this decoder skips without validating — confirmed
// against real, unmodified .sff v2 files (see testdata/README.md), where
// this prefix precedes the PNG magic bytes for every PNG-format sprite.
func decodeV2PNG(format, width, height int, data []byte) (*V2Image, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("sff: v2 sprite: PNG pixel data too short (%d bytes, need at least 4 for the length prefix)", len(data))
	}
	if err := checkSpriteDimensions(width, height); err != nil {
		return nil, err
	}
	// Check the PNG's own header before png.Decode allocates from it.
	cfg, err := png.DecodeConfig(bytes.NewReader(data[4:]))
	if err != nil {
		return nil, fmt.Errorf("sff: v2 sprite: decoding PNG pixel data: %w", err)
	}
	if err := checkSpriteDimensions(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data[4:]))
	if err != nil {
		return nil, fmt.Errorf("sff: v2 sprite: decoding PNG pixel data: %w", err)
	}

	bounds := img.Bounds()
	if bounds.Dx() != width || bounds.Dy() != height {
		return nil, fmt.Errorf("sff: v2 sprite: PNG dimensions %dx%d do not match declared %dx%d size", bounds.Dx(), bounds.Dy(), width, height)
	}

	switch format {
	case V2FormatPNG8:
		paletted, ok := img.(*image.Paletted)
		if !ok {
			return nil, fmt.Errorf("sff: v2 sprite: PNG8 pixel data is not an indexed (8-bit palette) PNG")
		}
		pixels := make([]byte, width*height)
		for y := 0; y < height; y++ {
			srcRow := paletted.Pix[y*paletted.Stride : y*paletted.Stride+width]
			copy(pixels[y*width:(y+1)*width], srcRow)
		}
		return &V2Image{Width: width, Height: height, BytesPerPixel: 1, Pixels: pixels}, nil

	case V2FormatPNG24:
		// Ikemen GO decodes formats 11 and 12 alike and keeps the PNG's
		// alpha, so only an opaque PNG is narrowed to RGB.
		if !isOpaqueImage(img) {
			return &V2Image{Width: width, Height: height, BytesPerPixel: 4, Pixels: straightRGBA(img, width, height)}, nil
		}
		rgba := straightRGBA(img, width, height)
		pixels := make([]byte, width*height*3)
		for i := 0; i < width*height; i++ {
			copy(pixels[i*3:i*3+3], rgba[i*4:])
		}
		return &V2Image{Width: width, Height: height, BytesPerPixel: 3, Pixels: pixels}, nil

	case V2FormatPNG32:
		return &V2Image{Width: width, Height: height, BytesPerPixel: 4, Pixels: straightRGBA(img, width, height)}, nil

	default:
		// Unreachable: DecodeV2Sprite only routes V2FormatPNG8/24/32 here.
		return nil, fmt.Errorf("sff: v2 sprite: unsupported PNG pixel format %d", format)
	}
}

// straightRGBA returns img's pixels as straight (non-premultiplied) RGBA,
// RGB as stored even where alpha is 0: this is what Ikemen GO keeps at
// decode time.
func straightRGBA(img image.Image, width, height int) []byte {
	pixels := make([]byte, width*height*4)
	if stored, stride, ok := storedStraightRGBA(img); ok {
		for y := 0; y < height; y++ {
			copy(pixels[y*width*4:(y+1)*width*4], stored[y*stride:])
		}
		return pixels
	}
	bounds := img.Bounds()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			c := color.NRGBAModel.Convert(img.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			i := (y*width + x) * 4
			pixels[i] = c.R
			pixels[i+1] = c.G
			pixels[i+2] = c.B
			pixels[i+3] = c.A
		}
	}
	return pixels
}

// storedStraightRGBA returns the bytes img holds and their row stride when
// they already are straight RGBA, which is so of the 8-bit true colour images
// png.Decode returns. Reading those pixel by pixel allocates for each one.
func storedStraightRGBA(img image.Image) ([]byte, int, bool) {
	switch src := img.(type) {
	case *image.NRGBA:
		return src.Pix, src.Stride, true
	case *image.RGBA:
		// Premultiplied and straight are the same bytes when opaque.
		return src.Pix, src.Stride, src.Opaque()
	}
	return nil, 0, false
}

// isOpaqueImage reports whether every pixel of img is fully opaque.
func isOpaqueImage(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}
