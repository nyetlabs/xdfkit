# KP format

WinOLS map pack (`*.kp`), read and written by `kp/`. Integers are little-endian. A string is an int32 byte count, that many ISO-8859-15 bytes, and a NUL. A zero count has no NUL, except OLS5 map `ID` (see 8xx).

The Go structs are the record layouts. `kp/codec.go` walks fields in declaration order (tag grammar at the top of that file). JSON names are those fields with a lower-case first letter (`kp-defaults.json`, `model.md`). File, Project and Folder always use that walk. 5xx and 8xx use a hand walk for Map and Axis (`kp/ols5.go`); their `kp` tags are not the source of truth for those series.

## Versions

The int32 at offset 0x10 is a decimal header id. Routing keys off the hundred series (`id/100`); hex/BCD does not show a clear major/minor/patch split. Known samples: 113/116 (1xx), 245 (2xx hybrid), 292/329 (2xx/3xx), 503/597 (5xx), 839/855/859 (8xx). Walk names match `kp-defaults.json` pools.

| Series (samples) | WinOLS | Walk | Value at 0x14 | Fixed header ends | Maps |
| --- | --- | --- | --- | --- | --- |
| 1xx (113, 116) | | 100 | 0 | 0x5c | inline |
| 2xx hybrid (245) | | 200+300 | 0 | 0x5c | zip entry `intern` |
| 2xx/3xx (292, 329) | 292: 2.24 | 200+300 | file length | 0x60 | zip entry `intern` |
| 5xx (503, 597) | | 500 | file length | 0x60 | zip entry `intern` |
| 8xx (839, 855, 859) | 839: 5.92; 855: 5.93; 859: 5.94 | 800 | file length | 0x60 | zip entry `intern` |

WinOLS column is the product version that wrote a sample when known (not a layout key). 329 is accepted; archived packs use 292. Hybrids, 5xx, and 8xx are read-only. OLS5 string modes: `kp/ols5.go`.

The KP `Version` string is commonly `OLS 5.0 (Windows)` on 1xx through 8xx and does not identify the WinOLS product version.

### V2 hybrid (sample 245)

Any 2xx/3xx with `HeaderLen` 0 (unconfirmed mid skip):

- Fixed header: V1-sized (`HeaderLen` 0)
- Project / maps: V2 zip; map walk is V1 plus `IDState`
- Axis `Backwards`: int32 plus a 1-byte pad (no LinkID / Comment / ImageSizePad)
- Folder pad 14
- Header-body mid without term2a / `"Binary data"`

### 5xx trailers

Trailer and `MarkedExtra` lengths follow the tens band (`id/10`):

- 50x (sample 503): shorter trailers
- Other 5xx (sample 597): longer trailers

### 8xx (samples 839, 855, 859)

Unconfirmed details in `kp/ols5.go` (forward map/axis walk), `kp/ols5_scan.go` (size recovery), `kp/header8xx.go` (folder sep): name/version trailers 105/109; EndTag ends in `02 00 00 00` then a printable project name (first four bytes vary); eight bytes between zip and `MapsTag`; folder blob; axis `TailPad` `0,0,-1,0,0`; `MarkedExtra` often 73 with long comments after it. If the dword before axis X is `0x800000`, it is `PreX` (855; absent on 839; peek, not exact id).

The map walk itself is forward (Marked through Term2), with thin entry points per header (`codeOLS5Map859` / `855` / `8xx` / `5xx`). Variable `MarkedExtra` and axis `TailPad` lengths are still recovered by look-ahead in `ols5_scan.go` when no length field is known (unconfirmed); that is recovery, not the intended layout.

Header 859 (MEVD17 sample): `CommentPre` is 16 bytes (12 on 839/855); one extra dword (`ImageSizeExtra`) after `ImageSizePad` before `Addr2`. `MarkedExtra` may embed enum label tables (tens of KiB); size is found by a trailer-gated IdName scan with a map-head check. Empty name at the usual +73 end is accepted only when the next trailer-gated name is about one map away (avoids swallowing the next map). The intern map count can exceed the maps that fit before the OLS5 post-maps stub; parse stops at the stub.

Empty map `ID` is length 0 plus a trailing NUL (`strOLS5ID`); empty `Comment` is length 0 with no NUL.

WinOLS map-list CSV and JSON share the same property names (`{"maps":[...]}`). Local checks: 839 pair confirms `RWin` / `ViewMode` / `Signed`; 855 csvgaps confirms `bDelta`/`bPercent` <-> `Difference`/`Percent` and `bOriginal` <-> `Original` (ignore-factor). Original-view `bOriginalValues` appears in CSV/JSON only (KP vs normal differs by cursor alone; not a map-pack field). KP stays `Marked`; CSV `Marker` unmatched.

### Fixtures and defaults

CI parse smoke uses minimal complete packs under `testdata/kp/` (one few-map fixture per header family: 116, 292, 245, 503, 597). Full private saves stay in `testdata/local/`; the frozen ecuxplot archive is separate and not for new fixtures.

Every archived pack ends with `33 88 72 98`. `EndOffset` is that marker's offset (file length minus 4). KP-only residue defaults in `kp-defaults.json` are pooled by hundred (`"100"`, `"200+300"`, `"500"`, `"800"`); `"default"` holds values shared by at least two pools.

## Layout

```mermaid
flowchart TD
  subgraph file [File]
    A["signature, header id, length"] --> B["fixed header through 0x5c or 0x60"]
    B --> C["filename, version, header body"]
    C --> D["EndOffset and end tag"]
    D --> E[Project]
  end
  E --> F[Maps]
  F --> G["MapsTag, folders, trailing bytes"]
  F --> H["113 and 116: count, then records"]
  F --> I["2xx/3xx/5xx/8xx: zip length, then the zip"]
  I --> J["intern: flag 0, count, records"]
```

`FixedHeader` (0x18 through the fixed end) and `HeaderBody` (version string through `EndOffset`), plus `Project.Trailing`, are kept raw. After `EndOffset`: end tag, project name/version (and trailers on 5xx/8xx), then `Build`. Field sizes and tag constants: `kp/` structs.

Maps, then `MapsTag`, then folders:

- 1xx: int32 count, then map records
- 2xx/3xx/5xx/8xx: int32 zip length, then the zip; folders follow. Inflated `intern` is flag 0, count, records

Each folder: id, `BuiltIn` (9000 My maps, 9001 Hexdump, else 0), name, flags, style, pad. This reader keeps the table as stored.

## Round trip

`Parse` and `Encode` share one walk. Encode writes the length at 0x14 and `EndOffset` for non-hybrid 2xx/3xx. Encode of V2 hybrids, 5xx, and 8xx is not supported.

- 1xx: parse then encode is byte-identical (including the KP file's own JSON in between). A KP written from the model carries cleaned display text (`model.md`), so those bytes match when that text was already clean.
- non-hybrid 2xx/3xx: original zip reused while the map block is unchanged; a changed block is re-deflated with Go `compress/flate` level 9. Inflated block and bytes outside the zip match aside from the two lengths

Parse and Encode fail when:

- a bool is not 0 or 1, a string has no NUL, or a free-editable list length is not a multiple of 4
- bytes remain after the maps on non-hybrid 2xx/3xx
- a map fails layout sanity: width not in 1..8, cols/rows outside 0..4096, precision outside -1..16, factor NaN/Inf or abs > 1e15, or a zero-dim stub with `end != start`
- maps disagree on `ImageSize`

A parse error on a known header names the id and 0x14 value (`@0xb6 header 383 headerLen 18090 headerBody: ...`). An unknown id fails as `unknown kp header N`.

Stale map `End` (not equal to start + byte length) is not a decode failure; that is lint MP01.

## Zip on 292+

One local entry, name `intern`, method 8. Archived streams match zlib 1.2.x raw deflate at level 9. Go's deflate differs, so a rewritten file must update the zip length, the length at 0x14, and `EndOffset`.

## Map

Order is the `kp.Map` struct. Writers need:

- `Marked` -> model `vislevel` 1 when set, else 0
- `Type` (HelpEn Type/Typ), `DataOrg` / `Width`, `Radix` (10/16/2): [Enums](#enums)
- `ID` (short name), `Name` (long description), optional `Comment` (v2)
- `Range`: three low/high pairs for 8/16/32-bit raw spans. Without a template, the pair for the map's width is the model's min/max converted to raw; the other pairs stay at defaults. The model omits min/max when the KP pair is that default.
- Flags: `Reciprocal`, `Signed` (HelpEn `bSigned`), `Difference` / `Percent` / `Original` (HelpEn `bDelta` / `bPercent` / `bOriginal`)
- `RWin`, `ViewMode` (1 text, 2 2D, 3 3D)
- `Cols`, `Rows`, `Precision`, `Value` (description, units, factor, offset)
- `Start`, `End` (`End` = start + byte length; MP01 in `autocorrect.md`), `ImageSize`, `Addr2`
- Axes `X`, `Y`: [Axis](#axis)
- `StoredCols` / `StoredRows` follow `Cols`/`Rows`, swapped on Type 5 (2D inverse)
- Other view-state after Y is residue; see `kp.Map`

## Axis

Both records are stored on every map. WinOLS uses X for 1D, X and Y for 2D, neither for a single value.

| Field | Notes |
| --- | --- |
| `Value` | description, units, factor, offset |
| `DataSource` | HelpEn DataSrc; [Enums](#enums). Address matters for image sources |
| `Addr`, `DataOrg`, `Width`, `Radix` | `Width` is element size in bytes |
| `Backwards` | HelpEn bRueckwaerts / bBackwards: image stays stored order; WinOLS shows high end first |
| `Reciprocal` | HelpEn bKehrwert / bReciprocal |
| `Precision`, `Signed` | |
| `Values` | free-editable list: length is 4x point count; points packed in element DataOrg, zero-padded |
| `DataHeader` | bytes before axis data treated as header (0/1/2/4); model `header` |
| `SignatureByte` | `-1` means none; model `signature`, omitted for `-1` |

On 292/329, `Backwards` and `Reciprocal` are bytes 0 and 1 of a 4-byte flag word (`00 01 00 00` when Reciprocal is ticked). The high two bytes are `FlagPad`. The byte after the 9-byte `BackwardsPad` is `ReciprocalPad` (0). On 1xx, `Reciprocal` follows `Backwards`. On 245 it follows the 1-byte hybrid pad. On 5xx and 8xx it is the byte after the 9-byte pad (unconfirmed).

On 292/329, `Values` is empty except on free-editable axes. Free editable (datasource 4) clears the axis address and sets factor to 1.

## Enums

| Field | Values |
| --- | --- |
| Type (Typ) | 2 single, 3 1D, 4 2D, 5 2D inverse |
| DataOrg | 1 8-bit, 2 16-bit HiLo, 3 16-bit LoHi, 4 32-bit HiLo, 5 32-bit LoHi, 6 float HiLo, 7 float LoHi |
| DataSrc | 0 ordinal, 1 EEPROM, 2 EEPROM add, 3 EEPROM subtract, 4 free editable, 5 EEPROM backwards |
| Radix | 10, 16, 2 (omitted -> 10; radix 0 crashes WinOLS) |

## EEPROM storage

Displayed point i, after conversion:

- **add** (datasource 2): `raw[0] + ... + raw[i]` (no wrap)
- **subtract** (datasource 3): `2^bits - (raw[i] + ... + raw[n-1])` (no wrap); last raw is the gap to the top of the range
- **backwards** (datasource 5): `raw[n - 1 - i]`

The model keeps `axis.stored` as `absolute`, `add`, `subtract`, or `backwards`. Mislabelled packs are fixed by DS01/DS02 (`autocorrect.md`). XDF live helpers for add/subtract: `stamp-and-metadata.md`.

## WinOLS 2.24 exports

Compared with an imported pack: header 292; `End` rewritten to start + byte length where stale; `Cursor` / `Marked` / `ViewScale` may change on opened maps; `intern` matches zlib level 9.
