package sff

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// pcxHeaderSize is the fixed size, in bytes, of a standard PCX file header.
const pcxHeaderSize = 128

// pcxPlanesOffset is the header offset of the color-plane count byte.
const pcxPlanesOffset = 65

// pcxRGBPlanes is the color-plane count of a 24-bit (direct RGB) PCX.
const pcxRGBPlanes = 3

// isPCX3Plane reports whether data starts with a PCX header declaring 3 color
// planes (direct RGB, no trailing palette block).
func isPCX3Plane(data []byte) bool {
	return len(data) > pcxPlanesOffset && data[pcxPlanesOffset] == pcxRGBPlanes
}

// PCXImage is a decoded PCX-encoded sprite: its pixel dimensions and a
// row-major pixel buffer. A 1-plane sprite holds palette index values (one
// byte per pixel) and carries no palette (RGB) data — its actual colors are
// resolved separately against the sprite's (possibly shared) palette. A
// 3-plane (24-bit) sprite holds its real colors directly, as interleaved
// R, G, B bytes — see .vibe/decisions/022-pcx-3-plane-sprites-decode-to-direct-rgb.md.
type PCXImage struct {
	// Width is the image width in pixels.
	Width int
	// Height is the image height in pixels.
	Height int
	// BytesPerPixel is 1 when Pixels holds palette indices, 3 when it holds
	// interleaved R, G, B bytes. 0 means indexed (an image built by hand
	// without setting it).
	BytesPerPixel int
	// Pixels is the row-major pixel buffer, of length
	// Width*Height*BytesPerPixel.
	Pixels []byte
}

// errNoPCXData is the error of a PCX image that stops at its header.
var errNoPCXData = errors.New("sff: pcx: no RLE data")

// pcxInfo is what a PCX header says of its image. bytesPerPixel is its color
// plane count, 1 or 3.
type pcxInfo struct {
	width, height, bytesPerLine, bytesPerPixel int
}

// parsePCXHeader reads and checks the header data starts with; data may stop
// there.
func parsePCXHeader(data []byte) (pcxInfo, error) {
	if len(data) < pcxHeaderSize {
		return pcxInfo{}, fmt.Errorf("sff: pcx data too short for header: got %d bytes, need at least %d", len(data), pcxHeaderSize)
	}
	if encoding := data[2]; encoding != 1 {
		return pcxInfo{}, fmt.Errorf("sff: pcx: unsupported encoding %d, only RLE (1) is supported", encoding)
	}
	if bpp := data[3]; bpp != 8 {
		return pcxInfo{}, fmt.Errorf("sff: pcx: unsupported bits per pixel %d, only 8 is supported", bpp)
	}
	planes := int(data[pcxPlanesOffset])
	if planes != 1 && planes != pcxRGBPlanes {
		return pcxInfo{}, fmt.Errorf("sff: pcx: unsupported color plane count %d, only 1 or 3 is supported", planes)
	}

	xmin := int(binary.LittleEndian.Uint16(data[4:6]))
	ymin := int(binary.LittleEndian.Uint16(data[6:8]))
	xmax := int(binary.LittleEndian.Uint16(data[8:10]))
	ymax := int(binary.LittleEndian.Uint16(data[10:12]))
	if xmax < xmin || ymax < ymin {
		return pcxInfo{}, fmt.Errorf("sff: pcx: invalid image bounds (xmin=%d, ymin=%d, xmax=%d, ymax=%d)", xmin, ymin, xmax, ymax)
	}

	h := pcxInfo{
		width:         xmax - xmin + 1,
		height:        ymax - ymin + 1,
		bytesPerLine:  int(binary.LittleEndian.Uint16(data[66:68])),
		bytesPerPixel: planes,
	}
	if h.bytesPerLine <= 0 {
		return pcxInfo{}, errors.New("sff: pcx: invalid bytes-per-line value")
	}
	if h.bytesPerLine < h.width {
		return pcxInfo{}, fmt.Errorf("sff: pcx: bytes-per-line %d is smaller than image width %d", h.bytesPerLine, h.width)
	}
	if err := checkSpriteDimensions(h.width, h.height); err != nil {
		return pcxInfo{}, err
	}
	// The decoder reads bytesPerLine bytes of each scanline, not only the width: a header with a
	// 3-pixel width and 25,604 bytes per line would take 655 million steps (5 s) from 145 bytes.
	if err := checkDataLength("pcx scanlines", h.bytesPerLine*h.bytesPerPixel*h.height); err != nil {
		return pcxInfo{}, err
	}
	return h, nil
}

// pcxRepeatedTailAllowance is how many scanline bytes past 32 times the data DecodePCX still decodes.
const pcxRepeatedTailAllowance = 1 << 16

// DecodePCX decodes RLE-compressed, 8-bit indexed PCX image data — the
// pixel encoding used by MUGEN/Ikemen GO .sff v1 sprites — into a pure
// pixel buffer. It reads the standard 128-byte PCX header embedded in data
// to recover the image's own width and height, then RLE-decodes the
// scanline data that follows.
//
// Only 8-bit, RLE-encoded PCX data with 1 plane (palette indices) or 3
// planes (24-bit RGB, returned as interleaved R, G, B bytes with
// BytesPerPixel 3) is supported; anything else returns a descriptive error,
// as does corrupted or truncated data, rather than panicking. A 3-plane
// scanline is an R row, a G row, then a B row, each bytesPerLine long; an
// RLE run may cross plane boundaries within a scanline.
func DecodePCX(data []byte) (*PCXImage, error) {
	h, err := parsePCXHeader(data)
	if err != nil {
		return nil, err
	}
	rle := data[pcxHeaderSize:]
	if len(rle) == 0 {
		return nil, errNoPCXData
	}
	width, height := h.width, h.height
	bytesPerLine, bytesPerPixel := h.bytesPerLine, h.bytesPerPixel

	lineLen := bytesPerLine * bytesPerPixel
	// An RLE run gives at most 63 bytes for 2, so the scanlines cannot be more than 32 times the data plus
	// what a sprite cut a little short repeats (Ikemen GO reads the last byte again past the end): a header that
	// asks for 46 MB of scanlines from 142 bytes takes seconds to decode and holds nothing.
	if lineLen*height > 32*len(rle)+pcxRepeatedTailAllowance {
		return nil, fmt.Errorf("sff: pcx: %d scanline bytes from %d bytes of data", lineLen*height, len(rle))
	}
	pixels := make([]byte, width*height*bytesPerPixel)
	// next is Ikemen GO's RlePcxDecode read (image.go:1067-1096): past the
	// end of the data it reads the last byte again, so a truncated sprite
	// still decodes (Yamcha's 4000,0).
	cursor := 0
	exhausted := false
	next := func() byte {
		b := rle[cursor]
		if cursor < len(rle)-1 {
			cursor++
		} else {
			exhausted = true
		}
		return b
	}
	line := make([]byte, 0, lineLen)

	for y := 0; y < height; y++ {
		line = line[:0]
		for len(line) < lineLen {
			b := next()
			count, value := 1, b
			if b&0xC0 == 0xC0 {
				count, value = int(b&0x3F), next()
			}
			// Past the end, the last byte repeats forever: an empty run
			// there would never fill the line (Ikemen GO hangs on it).
			if count == 0 && exhausted {
				return nil, errors.New("sff: pcx: RLE data ends on an empty run before the image is full")
			}
			// A run past the end of the scanline is cut there, as Ikemen GO
			// does.
			for i := 0; i < count && len(line) < lineLen; i++ {
				line = append(line, value)
			}
		}
		// Fast path: a 1-plane scanline is already the pixel row.
		if bytesPerPixel == 1 {
			copy(pixels[y*width:(y+1)*width], line[:width])
			continue
		}
		out := pixels[y*width*3 : (y+1)*width*3]
		for x := 0; x < width; x++ {
			out[x*3] = line[x]
			out[x*3+1] = line[bytesPerLine+x]
			out[x*3+2] = line[2*bytesPerLine+x]
		}
	}

	return &PCXImage{Width: width, Height: height, BytesPerPixel: bytesPerPixel, Pixels: pixels}, nil
}
