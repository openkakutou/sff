---
status: done
depends_on: []
---
# The v2 writer refuses a link that goes nowhere

## Description
`SerializeV2`, `AddV2Sprite` and `ReplaceV2Sprite` accept a sprite linked to a later one. Ikemen GO draws such a sprite as nothing (image.go `loadSff` @ 54d4148a) and `ResolveSpritePixels` answers with an error, so an editor can save a sheet whose sprite has disappeared. The v1 writer already handles its own case (v0.10.3).
🔒 MUST: MUGEN 1.0/1.1 and Ikemen GO, verified against Ikemen GO (roadmap decision 038).

## Acceptance Criteria
- [x] A link the format cannot express is written as a copy of the image, or refused with a clear error; it never saves a sprite that reads back as nothing

## Result
A sprite or a palette linked to a later one is written as a copy; a link out of the table, to itself or in a loop is refused (decision 026, as decision 025 for v1). Removing or replacing the most linked sprite in each of the collection's 109 sheets with links: 6,606 sprites compared, none changed that should not. Sprites linked to a replaced one follow it, as in v1.
