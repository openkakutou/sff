---
status: done
depends_on: []
---
# A linked SFF v2 sprite gives its pixels

## Description
In an SFF v2 a sprite with no data of its own is linked to another one's. `Load` lists it, but `ResolveSpritePixels` answers "linked/shared v2 sprite pixel data is not yet supported" (resolve_sprite.go:145), so the game draws a grey placeholder in its place: six layers of the Otherworldly Forest stage (group 29, image 1, among others; seen on 2026-12-22, stage#040). How many sprites of the characters, stages and lifebars of the `ikemen-quick-versus` collection are linked is not counted.
🔒 MUST: MUGEN 1.0/1.1 and Ikemen GO, verified against Ikemen GO (roadmap decision 038).

## Acceptance Criteria
- [x] A linked v2 sprite has the pixels Ikemen GO shows, with its own axis and palette, a link that goes nowhere being an error
- [x] The number of such sprites in the collection is given, per kind of file, and none fails any more

## Result
A linked v2 sprite takes the pixels, size and colour depth of the earlier sprite it links to, with its own palette bank and axis (Ikemen GO, image.go `shareCopy` @ 54d4148a); a link to itself, to a later sprite or out of the table is an error. The collection's 712 sheets hold 9963 linked sprites: 9414 in 85 sheets of 77 characters (Ash XIII alone 1314), 218 in lifebars, 5 in one stage, 326 in Ikemen GO's own files. Every sprite of the 712 sheets now gives its pixels.
