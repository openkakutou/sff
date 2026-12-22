---
date: 2026-12-22
status: accepted
---
# The v2 writer copies the data of a link Ikemen GO cannot follow

**Context:** A `V2WriteSprite` without pixel data names the sprite it reuses through `LinkedIndex`; a `V2WritePalette` without color data does the same for a palette bank. Ikemen GO (image.go `loadSff`, commit 54d4148a) follows a sprite link only to an earlier sprite (`indexOfPrevious < i`); any other link leaves the sprite without an image, so it is drawn as nothing. Its palette loader (`loadPalettes`) reads a bank linked to a later bank as its first palette. Before backlog item 022, `SerializeV2` wrote such links as given, `ResolveSpritePixels` answered with an error for them (backlog item 021), and `AddV2Sprite` did not check where a link ended.

**Decision:** `SerializeV2` follows each empty sprite's and bank's link chain to the data it asks for. A link to an earlier entry is written as a link. A link to a later entry is written as a copy: the sprite gets the owner's `PixelData`, `Format`, `ColorDepth`, `Width` and `Height` (the reader draws the owner's size), the bank gets the owner's `ColorData` and `ColorCount`, and `LinkedIndex` is 0; key, axis and `PaletteIndex` are kept. Entries are handled in order, so a link to an earlier entry that was itself copied is readable. Links that are out of range, point at their own entry or never reach data are refused. `AddV2Sprite` and `AddV2Palette` refuse a link that never reaches data. `RemoveV2Sprite`, `RemoveV2Palette` and `ReplaceV2Sprite` keep their rules (first dependent inherits, others relink to it, dependents of a replaced sprite keep following it), and their results are written through `SerializeV2`, so a repaired link that ends up forward is copied.

**Reason:** Same outcome as decision 025 for v1: every link the writer accepts reads back as asked, in this library and in Ikemen GO, with no change to the reader. An editor can still link a sprite to a later one. Checked on the 109 sheets of the `ikemen-quick-versus` collection that have linked sprites: removing, then replacing, the owner with most dependents leaves every sampled other sprite's pixels as they were (replacement: dependents show the new pixels).

**Rejected alternatives:**
- *Refuse every link to a later entry.* Allowed by the acceptance criteria, but an editor could then never link to a sprite added after it.
- *Always write a copy.* This grows every file, even when the link is readable as written.
