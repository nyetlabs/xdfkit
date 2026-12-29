# Autocorrect (`lint` and `fix`)

Fixing KP files mechanically against the flash image. Implemented in `lint/` (DS/AX/XR/MP/RC codes below); exposed as `api.Lint` / `api.Fix`. Axis datasource formulas: `kp-format.md`. Finding field details: `go doc go.nyet.org/xdfkit/api`.

## Consumer contract

- `Finding.rule`: stable category code (two-letter prefix + two-digit serial).
- `Finding.confidence`: `high` / `medium` / `low` / `n/a` - how safe auto-fix is. Default `fix` applies high only. This is the only ordinal level xdfkit defines.
- `Finding.id`: `{rule}@0x{addr}:{n}` (points, or byte length for map findings). MP02 adds the second map's start, length, and both indexes so two pairs at one start stay distinct.
- Hold / print policy for corpus tools stays in the consumer. me7parity holds on `DS01` and `DS03`, and on `MP02` for handmade definitions (`integrations.md`).

| Prefix | Group |
| --- | --- |
| `DS` | axis-source (datasource / signedness) |
| `AX` | axis-geom (size / address) |
| `XR` | axis-report |
| `MP` | map |
| `RC` | me7-record |
| `MG` | merge (not emitted by `lint/`) |

## CLI

- `xdfkit lint -i in.bin [--family me7|m3] [--rules RC01,RC02] [--json findings.json] in.kp`
  - One finding per axis; one per map for MP01/RC01/RC02/RC03 (copies with the same start and length share it); one per overlapping pair for MP02. Shared axes (same address and point count) are one finding. `--rules` filters.
  - Finding JSON is the caller interface: `id`, `rule`, `confidence`, `message`, evidence fields, optional `fix`, and `maps`. MP01 and MP02 do not read the image, though every run needs one; DS/AX/XR and RC read it. DS01/DS03 and RC are ME7-only; DS02/AX01 are M3/M5-only.
  - RC rules attach an ME7 `record` (`model.md`) and a `cause` string (`values-pad`, `table-late`, `axis-pad`, `axis-width`, `shape`, `record-start`, or empty).
  - Input may be KP, model JSON, or any other format `xdfkit` reads. Exits 1 when there are findings.
  - Model JSON may set `nolint` on an object (`RULE: reason`). A finding drops only when every map it names ignores that rule. A KP file has no nolint list.
- `xdfkit fix -i in.bin (-o out.kp | -n) [--rules DS01,DS02] [--min-confidence high|medium|low] [--only ID,...] [--findings findings.json] in.kp`
  - Applies proposed fixes (default: high confidence). `--findings` applies a reviewed lint JSON (all of its fixes by default). Writes KP to `-o` and refuses to overwrite without `--force`. `-n` reports without writing.
  - Before writing: re-parse the encoded output, compare, re-lint, and report what is left.
- `fix` mutates the decoded `kp.File` and re-encodes (`kp-format.md`, Round trip). Only decoded fixed-width fields change.

## Rules

| Rule | Detects | Fix | Confidence |
|---|---|---|---|
| DS01 | "subtract", "add", or "backwards" axis in an absolute-axis family (ME7) whose plain values are monotonic | datasource to "EEPROM" | high |
| DS01 | the same, monotonic only with the opposite signedness | datasource to "EEPROM" and toggle signed | medium |
| DS02 | plain axis in a delta family (M3/M5) that is not monotonic but, as "EEPROM, subtract", increases from 0 or more | datasource to "EEPROM, subtract" | high |
| DS03 | ME7 plain axis where only the opposite signedness is monotonic | toggle signed | medium |
| AX01 | M3/M5 8-bit axis whose previous byte disagrees with the size (plausible count 1-24 or declared data header; bare 0/255 is not a header) | set point count when that size is monotonic; else report only | medium when fixed, else n/a |
| AX02 | 8-bit axis address not a valid reading, but a count and monotonic axis sit within ±4 bytes | move axis address; only with `--only` or `--min-confidence low` | low |
| XR01 | all values identical; or no monotonic reading (ME7); or add/subtract that does not increase from 0 as subtract (M3/M5) | none; report only | n/a |
| MG01 | ME7 only, against me7info-located maps (origin `detected`): address or axis mismatch, or missing located map | `xdfkit merge --update` (`design.md`); not a lint rule | medium; report only |
| MP01 | map end other than start + byte length | set end address | high |
| MP02 | two maps whose data spans share a byte | none; report only | n/a |
| RC01 | ME7: 16- or 32-bit integer cells at an odd address | move start or axis per `cause`; no fix for `shape` / empty cause; only with `--only` or `--min-confidence low` | low when fixed, else n/a |
| RC02 | ME7: curve/map without image axes whose data starts with its own counts then monotonic axes (`cause` `record-start`), unless an axis falls in another map | move start to record values address; only with `--only` or `--min-confidence low` | low |
| RC03 | ME7: 8-bit axis-point table without an image axis that starts one byte late and whose length (0 and 1 included) is the raw byte before it; the count byte before that and strictly monotonic values from one byte earlier fit, and no object starts there or on the count byte (`cause` `table-late`) | move start back one byte and set length to the count; a single value becomes 1d; only with `--only` or `--min-confidence low` | low |

- Only image-reading integer axes with at least two points are checked; float axes skipped. MP01 checks every map without the image; MP02 compares map data spans (start through rows times cols times cell bytes) and skips a map with no length; abutting spans are not a finding. A same-span pair is not a finding when the map or a defined axis differs in units, factor, offset, or reciprocal, or when the ids match, the body and image-axis addresses and widths match, and the folders differ. RC01 every integer map of 16+ bits; RC02 every integer curve/map without image axes.
- RC03 checks one-row objects and reads the values with the object's signedness. A table is confirmed when another map uses an 8-bit axis of that length at the corrected address. An unused table (no map axis at either address, count 2 to 32) is reported only when the file has a confirmed table, not ignored by `nolint`, whose length differs from its count, because the same bytes occur by chance. Fixing the confirmed tables first hides the unused ones: apply both in one run or from a saved `--findings` file.
- Family: from the Bosch ident in the image (`.../ME7...` -> ME7; `.../M3...` / `.../M5...` -> delta). Images without one need `--family`.
