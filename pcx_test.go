package sff

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

// buildPCXHeader assembles a 128-byte PCX header with the given fields; the
// remaining header bytes (manufacturer, version, dpi, EGA palette, reserved,
// palette info, filler) are left at zero since the decoder does not inspect
// them.
func buildPCXHeader(encoding, bpp byte, xmin, ymin, xmax, ymax int, planes byte, bytesPerLine int) []byte {
	h := make([]byte, 128)
	h[0] = 0x0A // manufacturer, per the PCX spec, unused by the decoder
	h[1] = 5    // version, unused by the decoder
	h[2] = encoding
	h[3] = bpp
	binary.LittleEndian.PutUint16(h[4:6], uint16(xmin))
	binary.LittleEndian.PutUint16(h[6:8], uint16(ymin))
	binary.LittleEndian.PutUint16(h[8:10], uint16(xmax))
	binary.LittleEndian.PutUint16(h[10:12], uint16(ymax))
	h[65] = planes
	binary.LittleEndian.PutUint16(h[66:68], uint16(bytesPerLine))
	return h
}

func TestDecodePCX_DecodesMixedRunsAndLiterals(t *testing.T) {
	// 4x2 image. Row 0: a run of three 1s then a literal 2. Row 1: four
	// literal bytes (5, 6, 7, 8).
	data := buildPCXHeader(1, 8, 0, 0, 3, 1, 1, 4)
	data = append(data, 0xC3, 0x01, 0x02) // row 0: run(3, value=1), literal 2
	data = append(data, 5, 6, 7, 8)       // row 1: four literals

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	if img.Width != 4 || img.Height != 2 {
		t.Fatalf("got Width=%d Height=%d, want Width=4 Height=2", img.Width, img.Height)
	}
	want := []byte{1, 1, 1, 2, 5, 6, 7, 8}
	if !bytesEqual(img.Pixels, want) {
		t.Fatalf("got Pixels=%v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_HandlesRunSplitAcrossMaxRunLength(t *testing.T) {
	// A single RLE unit can only encode a run of up to 63 (0x3F) pixels, so
	// a 70-pixel-wide solid row must be split into two consecutive run
	// units: one of 63 and one of 7, both ending exactly at the
	// bytes-per-line boundary.
	data := buildPCXHeader(1, 8, 0, 0, 69, 0, 1, 70)
	data = append(data, 0xC0|63, 9) // run(63, value=9)
	data = append(data, 0xC0|7, 9)  // run(7, value=9)

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	if img.Width != 70 || img.Height != 1 {
		t.Fatalf("got Width=%d Height=%d, want Width=70 Height=1", img.Width, img.Height)
	}
	for i, p := range img.Pixels {
		if p != 9 {
			t.Fatalf("pixel %d = %d, want 9", i, p)
		}
	}
	if len(img.Pixels) != 70 {
		t.Fatalf("got %d pixels, want 70", len(img.Pixels))
	}
}

func TestDecodePCX_EscapesLiteralBytesThatLookLikeRunMarkers(t *testing.T) {
	// A raw pixel value >= 0xC0 must be encoded as a run of length 1 (its
	// top two bits would otherwise be mistaken for a run marker).
	data := buildPCXHeader(1, 8, 0, 0, 2, 0, 1, 3)
	data = append(data, 0xC1, 0xC5) // run(1, value=0xC5)
	data = append(data, 0x10)       // literal
	data = append(data, 0x05)       // literal

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	want := []byte{0xC5, 0x10, 0x05}
	if !bytesEqual(img.Pixels, want) {
		t.Fatalf("got Pixels=%v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_ErrorsOnDataTooShortForHeader(t *testing.T) {
	_, err := DecodePCX(make([]byte, 50))
	if err == nil {
		t.Fatal("expected an error for data shorter than the PCX header, got nil")
	}
	if !strings.Contains(err.Error(), "too short") {
		t.Fatalf("error %q does not mention the data being too short", err.Error())
	}
}

func TestDecodePCX_ErrorsOnUnsupportedEncoding(t *testing.T) {
	data := buildPCXHeader(2, 8, 0, 0, 3, 1, 1, 4) // encoding=2 is not RLE

	_, err := DecodePCX(data)
	if err == nil {
		t.Fatal("expected an error for unsupported encoding, got nil")
	}
	if !strings.Contains(err.Error(), "encoding") {
		t.Fatalf("error %q does not mention encoding", err.Error())
	}
}

func TestDecodePCX_ErrorsOnUnsupportedBitsPerPixel(t *testing.T) {
	data := buildPCXHeader(1, 4, 0, 0, 3, 1, 1, 4) // 4 bits per pixel unsupported

	_, err := DecodePCX(data)
	if err == nil {
		t.Fatal("expected an error for unsupported bits per pixel, got nil")
	}
	if !strings.Contains(err.Error(), "bits per pixel") {
		t.Fatalf("error %q does not mention bits per pixel", err.Error())
	}
}

func TestDecodePCX_ErrorsOnInvalidImageBounds(t *testing.T) {
	data := buildPCXHeader(1, 8, 3, 0, 0, 1, 1, 4) // xmax < xmin

	_, err := DecodePCX(data)
	if err == nil {
		t.Fatal("expected an error for xmax < xmin, got nil")
	}
}

// Ikemen GO's RlePcxDecode (image.go:1067-1096) reads the last byte again
// past the end of the data: a run marker without its value is its own value.
func TestDecodePCX_TruncatedRunReadsTheLastByteAgain(t *testing.T) {
	data := buildPCXHeader(1, 8, 0, 0, 1, 0, 1, 2)
	data = append(data, 0xC1) // run marker with no following value byte

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0xC1, 0xC1}; !bytesEqual(img.Pixels, want) {
		t.Fatalf("Pixels = %v, want %v", img.Pixels, want)
	}
}

// Data ending mid-scanline: the rest is the last byte (Yamcha's 4000,0).
func TestDecodePCX_DataEndingMidScanlineRepeatsTheLastByte(t *testing.T) {
	data := buildPCXHeader(1, 8, 0, 0, 3, 0, 1, 4)
	data = append(data, 0x01, 0x02) // only 2 of the 4 declared bytes present

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{1, 2, 2, 2}; !bytesEqual(img.Pixels, want) {
		t.Fatalf("Pixels = %v, want %v", img.Pixels, want)
	}
}

// A run past the end of the scanline is cut there (image.go:1086-1090).
func TestDecodePCX_RunExceedingTheScanlineIsCut(t *testing.T) {
	data := buildPCXHeader(1, 8, 0, 0, 1, 0, 1, 2) // width=2, bytesPerLine=2
	data = append(data, 0xC3, 0x05)                // run(3, ...) overflows the 2-byte line

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{5, 5}; !bytesEqual(img.Pixels, want) {
		t.Fatalf("Pixels = %v, want %v", img.Pixels, want)
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// FuzzDecodePCX checks DecodePCX never panics or hangs on arbitrary bytes
// and that any successful result has a pixel buffer matching its size.
func FuzzDecodePCX(f *testing.F) {
	f.Add(mustEncodePCXFuzz(f, &PCXImage{Width: 3, Height: 2, Pixels: []byte{1, 2, 3, 4, 4, 4}}))
	f.Add(mustEncodePCXFuzz(f, &PCXImage{Width: 1, Height: 1, Pixels: []byte{0}}))
	f.Add(append(buildPCXHeader(1, 8, 0, 0, 1, 0, 3, 2), 1, 2, 3, 4, 5, 6))
	f.Add(make([]byte, pcxHeaderSize))
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, data []byte) {
		img, err := DecodePCX(data)
		if err != nil {
			return
		}
		if len(img.Pixels) != img.Width*img.Height*img.BytesPerPixel {
			t.Fatalf("len(Pixels)=%d, want %dx%dx%d", len(img.Pixels), img.Width, img.Height, img.BytesPerPixel)
		}
	})
}

func mustEncodePCXFuzz(f *testing.F, img *PCXImage) []byte {
	f.Helper()
	data, err := EncodePCX(img)
	if err != nil {
		f.Fatalf("EncodePCX: %v", err)
	}
	return data
}

func TestDecodePCX_ThreePlane_DecodesRGBRowsIntoInterleavedPixels(t *testing.T) {
	// 2x2, bytesPerLine 2. Each scanline is an R row, a G row, a B row.
	data := buildPCXHeader(1, 8, 0, 0, 1, 1, 3, 2)
	data = append(data, 10, 20, 30, 40, 50, 60)    // row 0: R(10,20) G(30,40) B(50,60)
	data = append(data, 70, 80, 90, 100, 110, 120) // row 1: R(70,80) G(90,100) B(110,120)
	data = append(data, 0x0C)                      // trailing byte real files end with

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	if img.Width != 2 || img.Height != 2 || img.BytesPerPixel != 3 {
		t.Fatalf("got %dx%d bpp=%d, want 2x2 bpp=3", img.Width, img.Height, img.BytesPerPixel)
	}
	want := []byte{10, 30, 50, 20, 40, 60, 70, 90, 110, 80, 100, 120}
	if !bytesEqual(img.Pixels, want) {
		t.Fatalf("got Pixels=%v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_ThreePlane_OddWidthIgnoresPerPlanePadding(t *testing.T) {
	// Width 3, bytesPerLine 4: each plane row carries one padding byte (99).
	data := buildPCXHeader(1, 8, 0, 0, 2, 0, 3, 4)
	data = append(data, 1, 2, 3, 99, 4, 5, 6, 99, 7, 8, 9, 99)

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	want := []byte{1, 4, 7, 2, 5, 8, 3, 6, 9}
	if !bytesEqual(img.Pixels, want) {
		t.Fatalf("got Pixels=%v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_ThreePlane_RunCrossingPlaneBoundaryFillsBothPlanes(t *testing.T) {
	// 2x1, bytesPerLine 2: the scanline is 6 bytes 5,7,7,7,7,9 =
	// R(5,7) G(7,7) B(7,9). The run of four 7s spans R, G and B.
	data := buildPCXHeader(1, 8, 0, 0, 1, 0, 3, 2)
	data = append(data, 0x05, 0xC4, 0x07, 0x09)

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	want := []byte{5, 7, 7, 7, 7, 9}
	if !bytesEqual(img.Pixels, want) {
		t.Fatalf("got Pixels=%v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_ThreePlane_TruncatedScanlineRepeatsTheLastByte(t *testing.T) {
	data := buildPCXHeader(1, 8, 0, 0, 1, 0, 3, 2)
	data = append(data, 1, 2, 3, 4, 5) // 5 of the 6 bytes the scanline needs

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{1, 3, 5, 2, 4, 5}; !bytesEqual(img.Pixels, want) {
		t.Fatalf("Pixels = %v, want %v", img.Pixels, want)
	}
}

func TestDecodePCX_UnsupportedPlaneCounts_ReturnError(t *testing.T) {
	for _, planes := range []byte{2, 4} {
		data := buildPCXHeader(1, 8, 0, 0, 1, 0, planes, 2)
		data = append(data, make([]byte, 16)...)
		if _, err := DecodePCX(data); err == nil {
			t.Errorf("planes=%d: expected an error, got nil", planes)
		}
	}
}

func TestDecodePCX_SinglePlane_ReportsOneBytePerPixel(t *testing.T) {
	data := buildPCXHeader(1, 8, 0, 0, 1, 0, 1, 2)
	data = append(data, 3, 4)

	img, err := DecodePCX(data)
	if err != nil {
		t.Fatalf("DecodePCX returned error: %v", err)
	}
	if img.BytesPerPixel != 1 {
		t.Fatalf("got BytesPerPixel=%d, want 1", img.BytesPerPixel)
	}
}

// A header whose bytes per line is far wider than the image would make the decoder read
// 655 million bytes from 145 (found by FuzzDecodePCX, 5 s per call): it is refused.
func TestDecodePCX_BytesPerLineFarWiderThanTheImage_IsRefusedQuickly(t *testing.T) {
	data := make([]byte, pcxHeaderSize+8)
	data[0], data[1], data[2], data[3] = 0x0A, 5, 1, 8
	binary.LittleEndian.PutUint16(data[8:], 2)      // xmax: width 3
	binary.LittleEndian.PutUint16(data[10:], 25601) // ymax: height 25602
	data[pcxPlanesOffset] = 1
	binary.LittleEndian.PutUint16(data[66:], 25604) // bytes per line
	start := time.Now()
	_, err := DecodePCX(data)
	if err == nil {
		t.Fatal("want an error")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("took %v", took)
	}
}

// 142 bytes that declare 3 x 769 pixels with 59,652 bytes per line: 46 MB of scanlines to read, 2 s (found by
// a 10 minute run of FuzzDecodePCX).
func TestDecodePCX_ScanlinesFarBeyondWhatTheDataCanHold_AreRefusedQuickly(t *testing.T) {
	data := make([]byte, pcxHeaderSize+14)
	data[0], data[1], data[2], data[3] = 0x0A, 5, 1, 8
	binary.LittleEndian.PutUint16(data[8:], 2)    // width 3
	binary.LittleEndian.PutUint16(data[10:], 768) // height 769
	data[pcxPlanesOffset] = 1
	binary.LittleEndian.PutUint16(data[66:], 59652) // bytes per line
	start := time.Now()
	if _, err := DecodePCX(data); err == nil {
		t.Fatal("want an error")
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("took %v", took)
	}
}
