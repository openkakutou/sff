---
date: 2026-12-09
status: accepted
---
# v2 sprite alpha follows Ikemen GO: straight PNG alpha, version-forced palettes, one rule for every indexed format

**Context:** Backlog item 019, from the audit of 2026-11-21. Three v2 alpha rules differed from Ikemen GO, the verification reference (roadmap decision `038`):
- PNG24/PNG32 pixels were premultiplied, while `V2Image`, `ResolveSpritePixels` and the WASM output promise straight alpha. Semi-transparent edges came out darker.
- Palette alpha ignored the file version.
- Raw, PNG8 and RLE5 sprites forced index 0 transparent, while RLE8 and LZ5 used the palette's alpha.

An old code comment said a real PNG32 file decoded correctly only when premultiplied. That came from the test comparison: it read the reference PNG through `image.Image.At().RGBA()`, which Go premultiplies.

**Decision:**
- **PNG24/PNG32** decode to straight alpha, and every pixel keeps the RGB stored in the file, even at alpha 0. `EncodeV2Sprite` takes straight alpha too.
- **PNG24 with alpha.** Ikemen GO decodes formats 11 and 12 alike, so a PNG24 sprite whose PNG is not opaque (RGBA or tRNS) keeps its alpha there. It decodes here to 4 bytes per pixel, straight RGBA. An opaque PNG24 still decodes to 3 bytes per pixel, so `V2Image` keeps its shape for every PNG24 sprite in the real corpus: the 149 PNG24 sprites of its 94 v2 sheets are all opaque.
- **Palette alpha by version.** `ResolveV2Palette` forces the alpha of an SFF v2.0.0.0 file: index 0 is transparent and every other index is opaque. In this package's `V2Header.Version`, that is `Version[1]` (verlo2) `== 0`. Other versions keep the alpha byte stored in the file. `DecodeV2Palette` stays a decoder of the bytes as stored.
- **Indexed formats.** Raw, PNG8, RLE8, RLE5 and LZ5 sprites all use the palette's alpha as is. RLE5 now follows the same rule as RLE8 and LZ5, which completes decision `014` (an RLE5 port that has no real fixture). v1 PCX sprites keep index 0 transparent. This replaces the format split that decision `008`'s context describes, where PNG8 forced index 0 transparent. `ResolvePixels` keeps its explicit `AlphaRule`, as `008` decided.
- **Palette banks** whose length is not a multiple of 4, or that hold more than 256 colours, stay a clear error.

| Rule | Ikemen GO (commit `54d4148a`) | `sff` |
|---|---|---|
| PNG24/PNG32 decode | Both decoded to NRGBA (straight), alpha kept for PNG24 too. Premultiplied only at renderer upload, where alpha-0 RGB is also zeroed. `src/image.go:1448-1460`, `950-962` | Straight, RGB as stored; a non-opaque PNG24 comes back as RGBA |
| v2.0.0.0 palette | Index 0 alpha 0, the others 255. `src/image.go:2341-2350` | Same |
| Indexed formats | One palette lookup for every format, palette alpha as is (anims use mask 0). `src/image.go:1397-1467`, `src/shaders/sprite_lib.frag.glsl:130-133` | Same |
| Bank length | Reads `min(size/4, 256)` colours, drops a trailing partial colour. `src/image.go:2307-2329` | Error |
| MUGEN 1.0/1.1 | **Unverified.** No source available, and no MUGEN binary was run. | — |

**Reason:** Ikemen GO compatibility is a must. With these rules a sprite shows the same colours here as in Ikemen GO. The bank-length divergence follows decision `023`'s reasoning: no real file needs the truncation, and a silently truncated palette is worse than a clear error.

**Rejected alternatives:**
- *Keep premultiplied PNG pixels and change the docs instead.* Rejected: every consumer (the WASM `ImageData`, `game`'s renderers) expects straight alpha.
- *Always decode PNG24 to 4 bytes per pixel.* Rejected: it changes the pixel shape of every real PNG24 sprite, all opaque, for no visible difference.
- *Zero the RGB of alpha-0 PNG pixels, as Ikemen GO's renderer does.* Rejected: that is a rendering step, not decoding. An invisible pixel's RGB does not change what is drawn, and keeping it lets a write round trip preserve the file.
- *Apply the version rule inside `DecodeV2Palette`.* Rejected: it takes only the bank bytes and knows no version. Adding the version to it would change a public signature for one caller.
- *Truncate invalid banks like Ikemen GO.* Rejected, as for `.act` sizes in decision `023`.
