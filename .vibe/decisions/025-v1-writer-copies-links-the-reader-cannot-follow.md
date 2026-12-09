---
date: 2026-12-10
status: accepted
---
# The v1 writer copies the pixels of a link the reader cannot follow

**Context:** A `V1WriteSprite` without pixel data names the sprite it reuses through `LinkedIndex`. The reader (decisions 011 and 015, Ikemen GO's rule) cannot express every such link. A zero-length entry always takes the previous entry's image. An entry with only its palette block follows its link only when it points backward and is not 0. Before backlog item 020, `SerializeV1` wrote such links as they were, so the file read back another image or failed to load.

**Decision:** `SerializeV1` follows each empty sprite's link chain to the pixels it asks for. When the reader would resolve the entry as written to those pixels, the entry is written unchanged. Otherwise the entry gets a copy of the pixels, with `LinkedIndex` 0. If the copy would change the palette the reader resolves, the old palette becomes the sprite's own block. Links that are out of range, point at their own sprite, or never reach pixel data are refused. `RemoveV1Sprite` works from the slice as `SerializeV1` writes it. A sprite with a broken link does not make the removal fail unless the removed sprite is the link target.

**Reason:** Every link the writer accepts reads back as asked, in this library and in Ikemen GO, without changing the reader. Copying matches what `RemoveV1Sprite` already did to keep pixels. It lets an editor reuse sprite 0's image, which the format cannot express as a link.

**Rejected alternatives:**
- *Refuse every link the reader would read differently.* The acceptance criteria allow it, but an editor could then never reuse the first sprite's image, nor a later sprite's.
- *Always write a copy.* This grows every file, even when the link is readable as written.
