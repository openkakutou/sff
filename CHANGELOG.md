All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [Unreleased]

## [0.12.2] - 2026-12-24

### Fixed
- A PCX that asks for far more scanline bytes than its data can hold (more than 32 times the data plus 64 KiB) is refused at once: 142 bytes declaring 3 x 769 pixels with 59,652 bytes per line took 2 s to decode (found by a 10 minute run of `FuzzDecodePCX`, after v0.12.1's bound on the scanline bytes alone). The 562 sheets of the collection read the same (see the corpus test).

### Changed
- `TestCorpus_ReadersAgreeWithIkemenGO` reads a sheet of a folder named `chars` as a character's, which is what Ikemen GO does with its first sprite (`image.go:1860`); with `SFF_CORPUS_DIR` set to that folder four sheets (Kobun, Aquaman, Green Arrow, Sonic) were read as stage sheets and reported a difference that was the test's. The 562 sheets agree, and the one sheet nobody can load (`Scarlet Witch/Template.sff`: Ikemen GO panics with "failed to preload ... Template.sff EOF") is named in the test.

## [0.12.1] - 2026-12-24

### Fixed
- A PCX header whose bytes per line are far wider than its image is refused: 145 bytes declaring 3 x 25,602 pixels with 25,604 bytes per line took 5 s to decode (found by `FuzzDecodePCX`); the scanline bytes are now bounded by `MaxDataLength`.

### Added
- `FuzzDecodePalettes` (the `.act`, JASC, PNG and v1/v2 palette readers); the fuzz targets run for 20 s each on CI.

## [0.12.0] - 2026-12-24

### Fixed
- A v1 sheet is read as Ikemen GO reads it. A sprite without bytes shows the sprite its stored link names, pixels and palette, not the sprite before it; a sprite with bytes shows them, whatever its link says; a sprite that shares its palette takes the palette of the last sprite with bytes before it, sprite (0,0) included; the first sprite's palette is the last 768 bytes of its bytes (read from the file when they lie before it); any other sprite's palette follows the `0x0C` marker found backwards from its end, and its pixels stop there. On the 712 sheets of a real collection 74,029 of 686,156 sprites (10.8%, in 394 of 562 characters and 2 lifebars, no stage) change: 55,504 in pixels or palette, 18,524 in size. A v2 bank with the key of an earlier bank gets that bank's colours, a link to a later bank gives the first bank, and a sprite whose bank does not exist uses the first bank.
- `EncodePCX` ends its stream with the `0x0C` marker and refuses a width over 65534; `SerializeV1` writes the marker before a palette block, keeps the link of a sprite without pixels (a link to a later sprite is written as a copy), and, as `SerializeV2`, refuses a group, image, size, axis, link or palette index that does not fit 16 bits and a file over 4 GiB, naming the sprite.
- `RemoveV1Sprite` leaves every other sprite drawing what Ikemen GO draws: a sprite that changed gets its palette block, then a link to the sprite before it or a copy.

### Added
- `V1SpriteTable.PaletteOwner(i)` and `FirstSpriteWithBytes()`: which sprites share a palette, and which one a palette file recolours. `V1SpriteEntry.Next`.

### Changed
- A sprite without `PixelData` in `V1WriteSprite` is a zero-length sprite: a `Palette` on it is ignored (it used to make a sprite of 768 bytes that Ikemen GO reads as a broken image).

## [0.11.1] - 2026-12-23

### Changed
- True colour PNG sprites (formats 11 and 12) are decoded without one allocation per pixel: the 63 sprites of a real stage of 15 million pixels take 1.3 s instead of 2.4 s, with the same pixels.

## [0.11.0] - 2026-12-23

### Changed
- Opening a large SFF v1 sheet is about 20 times faster: 0.2 s instead of 4 to 6 s in a browser for sheets over 100 MB. The sizes are read from the images' headers, without decoding the images.
- One image that cannot be decoded no longer refuses its whole sheet: the error comes when that sprite is shown.

## [0.10.5] - 2026-12-23

### Fixed
- Saving an SFF v2 sheet no longer makes a sprite disappear when it reuses the image of a later sprite: the image is copied, as is a colour palette in the same case. A reuse that never reaches an image is refused.

## [0.10.4] - 2026-12-22

### Fixed
- A sprite of an SFF v2 sheet that reuses another sprite's image is read, with its own colours, as in Ikemen GO: it used to give an error. 77 characters of the real collection have such sprites, 9,414 in all.

## [0.10.3] - 2026-12-10

### Fixed
- A v1 sheet written with a sprite that reuses another sprite's image now reads back that image, in this library and in Ikemen GO. A reuse the file format cannot express (of the first sprite, of a later sprite, or after a sprite with another image) is written as a copy of the image, with the sprite's colours unchanged, instead of reading back another image or failing to load. A reuse that never reaches an image (a loop) is refused. Removing a sprite keeps every other sprite's image as the written file showed it, and removing a sprite whose reuse is broken is allowed.

## [0.10.2] - 2026-12-09

### Fixed
- Sprite colours and transparency now match Ikemen GO: semi-transparent edges of PNG sprites are no longer darkened, a PNG24 sprite whose image carries transparency keeps it, an SFF v2.0.0.0 sheet shows palette index 0 transparent and every other colour opaque, and every indexed v2 format (raw, PNG8, RLE8, RLE5, LZ5) takes its transparency from the palette.

## [0.10.1] - 2026-11-22

### Fixed
- Decoding a PCX sprite whose data ends on an empty run before the image is full returns an error instead of hanging (it froze `Load` and the WASM instance; introduced in 0.10.0).

## [0.10.0] - 2026-11-21

### Fixed
- PCX sprite data is decoded as Ikemen GO decodes it (RlePcxDecode): past the end of the data the last byte is read again, and a run past the end of a scanline is cut there, instead of failing the sprite (Yamcha's 4000,0).

## [0.9.0] - 2026-11-21

### Added
- `ResolveCharacterSpritePixels`: a character's sprite with its selected .act palette, as Ikemen GO draws it: in an SFF v1 sheet the .act replaces the first palette (sprite 0's and every sprite sharing it), sprites with their own palette keep theirs.

## [0.8.1] - 2026-11-17

### Fixed

- External palettes saved by Photoshop (`.act` files of 772 bytes, used by several real characters) are now accepted instead of rejected; they load with the same colors as in Ikemen GO.

## [0.8.0] - 2026-11-16

### Added

- Classic (v1) sheets containing truecolor sprites now load completely: those sprites appear in their real colors, with their solid background color made transparent, instead of making the whole sheet fail to load.

## [0.7.0] - 2026-11-15

### Added

- Editors can now add a sprite to a sheet, replace a sprite's image, or remove a sprite, for both classic (v1) and newer (v2) sheets; removing a sprite that other sprites reuse keeps those sprites looking exactly the same, and an unused v2 palette can be removed too.

## [0.6.0] - 2026-11-14

### Added

- Palettes can now be imported from and exported to JASC .pal files (in standard order, or in the reversed order some community files use) and indexed PNG images, in addition to .act files; damaged or unsupported files are refused with a clear error.

## [0.5.2] - 2026-11-12

### Fixed

- Classic (v1) sprite sheets in which many sprites reuse an earlier sprite's image no longer take a very long time to load: each image is now read once instead of once per sprite reusing it, so a crafted sheet of 100,000 such sprites loads in a few hundredths of a second instead of about 18 seconds.

## [0.5.1] - 2026-11-11

### Fixed

- Classic (v1) sprite sheets now report the right palette for every sprite: sprites that borrow another sprite's palette without being flagged as such, and flagged sprites of the first group and image, were numbered with a different palette than the one they are drawn with, which grouped sprites by palette wrongly.

## [0.5.0] - 2026-11-10

### Added

- Large classic (v1) sprite sheets now load with far less memory and noticeably faster — up to 30 times faster on a sheet of 2,000 sprites, and up to a second sooner in the browser on real 100 MB character sheets — with exactly the same sprites as before. Load and display costs are now measured and documented, with commands to reproduce them.

## [0.4.0] - 2026-11-10

### Added

- Corrupt or malicious sprite files can no longer make an app exhaust its memory: every declared image size, data length and sprite count is now checked against a safe limit and rejected with a clear error, while every real character file keeps loading as before. The readers are now covered by automated fuzz testing.

## [0.3.1] - 2026-09-02

### Fixed

- Fixed two more real-file decoding bugs found by the large real-file compatibility scan: a character sheet's last sprite could fail to load entirely when it reused an earlier sprite's palette, and legitimate extreme-aspect-ratio sprites (very wide and short, or very tall and narrow) were rejected as implausibly large. The handful of remaining, individually-confirmed corrupt or unsupported real files are now clearly and permanently documented rather than silently retried.

## [0.3.0] - 2026-08-24

### Added

- Decoding is now validated against a large corpus of real MUGEN/Ikemen GO character sprite sheets (99.995% of attempted sprites decode correctly), and two real-file decoding bugs this uncovered are fixed: certain sprites that reuse an earlier sprite's palette no longer fail to load.

## [0.2.0] - 2026-08-09

### Added

- Sprites using the v2 RLE5 pixel compression format can now be loaded and saved, ported directly from Ikemen GO's own reference decoder. Unlike every other supported format, RLE5 has not been validated against a real character file — none using it is known to exist yet — so this support should be treated as unproven until one turns up.

## [0.1.0] - 2026-08-09

### Added

- Read and write support for MUGEN/Ikemen GO sprite sheet (`.sff`) files, versions 1 and 2, including color palette resolution and external `.act` palette overrides — migrated standalone from `character`, with no dependency on it.
- Sprites using the v2 RLE8 and LZ5 pixel compression formats can now be saved, not just loaded — completing round-trip support for both formats. The RLE5 format remains unsupported for saving (as for loading), since no real character file using it has ever been found.
- Palette colors can now be edited and saved back for both v1 and v2 sprite files, and exported as a standalone `.act` palette file compatible with other MUGEN/Ikemen GO tools. Editing a color with an out-of-range value (outside 0-255) is rejected with a descriptive error instead of being silently corrupted.
- Web apps can now load and decode `.sff` sprite sheets directly in the browser, without a Go toolchain, via a WebAssembly build. Every tagged release automatically publishes the WebAssembly module alongside its matching browser glue file as downloadable assets.

[Unreleased]: https://github.com/openkakutou/sff/compare/v0.12.2...HEAD
[0.12.2]: https://github.com/openkakutou/sff/compare/v0.12.1...v0.12.2
[0.12.1]: https://github.com/openkakutou/sff/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/openkakutou/sff/compare/v0.11.1...v0.12.0
[0.11.1]: https://github.com/openkakutou/sff/compare/v0.11.0...v0.11.1
[0.11.0]: https://github.com/openkakutou/sff/compare/v0.10.5...v0.11.0
[0.10.5]: https://github.com/openkakutou/sff/compare/v0.10.4...v0.10.5
[0.10.4]: https://github.com/openkakutou/sff/compare/v0.10.3...v0.10.4
[0.10.3]: https://github.com/openkakutou/sff/compare/v0.10.2...v0.10.3
[0.10.2]: https://github.com/openkakutou/sff/compare/v0.10.1...v0.10.2
[0.10.1]: https://github.com/openkakutou/sff/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/openkakutou/sff/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/openkakutou/sff/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/openkakutou/sff/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/openkakutou/sff/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/openkakutou/sff/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/openkakutou/sff/compare/v0.5.2...v0.6.0
[0.5.2]: https://github.com/openkakutou/sff/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/openkakutou/sff/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/openkakutou/sff/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/openkakutou/sff/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/openkakutou/sff/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/openkakutou/sff/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/openkakutou/sff/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/openkakutou/sff/releases/tag/v0.1.0
