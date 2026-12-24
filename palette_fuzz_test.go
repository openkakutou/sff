package sff

import "testing"

// FuzzDecodePalettes feeds arbitrary bytes to every palette reader: none may panic or hang.
func FuzzDecodePalettes(f *testing.F) {
	f.Add(make([]byte, 768))
	f.Add(make([]byte, 1024))
	f.Add([]byte("JASC-PAL\r\n0100\r\n2\r\n0 0 0\r\n255 255 255\r\n"))
	f.Add([]byte("JASC-PAL\n0100\n999999999\n"))
	f.Add([]byte("\x89PNG\r\n\x1a\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, read := range []func([]byte) (Palette, error){
			DecodeV1Palette, DecodeV2Palette, DecodeExternalPalette, DecodePNGPalette,
			func(b []byte) (Palette, error) { return DecodeJASCPalette(b, 0) },
		} {
			read(data)
		}
	})
}
