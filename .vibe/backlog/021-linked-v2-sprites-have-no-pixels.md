---
status: in_progress
depends_on: []
---
# A linked SFF v2 sprite gives its pixels

## Description
In an SFF v2 a sprite with no data of its own is linked to another one's. `Load` lists it, but `ResolveSpritePixels` answers "linked/shared v2 sprite pixel data is not yet supported" (resolve_sprite.go:145), so the game draws a grey placeholder in its place: six layers of the Otherworldly Forest stage (group 29, image 1, among others; seen on 2026-12-22, stage#040). How many sprites of the characters, stages and lifebars of the `ikemen-quick-versus` collection are linked is not counted.
🔒 MUST: MUGEN 1.0/1.1 and Ikemen GO, verified against Ikemen GO (roadmap decision 038).

## Acceptance Criteria
- [ ] A linked v2 sprite has the pixels Ikemen GO shows, with its own axis and palette, a link that goes nowhere being an error
- [ ] The number of such sprites in the collection is given, per kind of file, and none fails any more
