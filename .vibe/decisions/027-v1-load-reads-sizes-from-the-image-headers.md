---
date: 2026-12-23
status: accepted
---
# Load reads the sizes of a v1 sheet from the image headers

**Context:** The table of a v1 sheet has no sizes, so `Load` decoded every image to learn its own (backlog item 015): 4 to 6 s in the WebAssembly build on real sheets over 100 MiB, against about 0.2 s for a v2 sheet.

**Decision:** `Load` reads the 128-byte PCX header of each sprite that owns an image, and checks that the data the table declares is in the file. No image is decoded. `Load` still refuses what the header or the file's length shows: a truncated file, an unsupported format, bad bounds, an image over the size limit, no data after the header. An image whose data cannot be decoded is reported when it is resolved, by `ResolveSpritePixels` or `ResolveV1Pixels`.

**Reason:** One kind of damage is concerned, data that ends on an empty run: every other one already decodes, as in Ikemen GO (image.go `RlePcxDecode`, commit 54d4148a). One damaged sprite no longer refuses the whole sheet, as in v2 where `Load` never decoded anything. On the 712 sheets of the `ikemen-quick-versus` collection, `Load` gives the same result before and after, without an error.

**Rejected alternatives:**
- *Decode in the background and report later.* `Load` has one result; every caller would have to wait for a second one.
- *An option to decode everything.* No caller needs it: resolving a sprite already reports it.
