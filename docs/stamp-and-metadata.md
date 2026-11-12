# Edit stamp and XDF metadata file

Every JSON and XDF output carries a stamp that tells whether its data was hand edited since xdfkit wrote it. XDF output comes with a metadata file holding what XDF can't represent. JSON is written in xdfkit canonical form `C(doc)`. Default output names replace the input's extension (`foo.kp` -> `foo.xdf`, `foo.json`). The XDF metadata file is `foo.meta.json` next to `foo.xdf`.

## Canonical text

- `C(doc)` matches `jq -S .` layout: 2-space indent, keys sorted by code point, UTF-8 without escaping non-ASCII, one trailing newline.
- Numbers follow Go types (Typed numbers). Scientific `E` form is used when it is strictly shorter than plain digits (`3.05E-5`, not `0.0000305`). jq 1.8 may reprint those as decimals; that spelling difference alone is `mixed` under the `jq -S .` digest. RFC 8785 compares by value and is unaffected.
- `canon/` computes `C` without calling jq. Layout tests may still compare to jq when the document has no E-preferring floats.
- Addresses stay below 2^53.

## Typed numbers

Implemented in `canon/typed.go`. Tags and YAML edge cases: `go doc go.nyet.org/xdfkit/canon`.

- Writing: integers as integer literals; whole floats with `.0`; other floats as the shorter of plain digits and scientific `E` form (capital E, no leading zeros in the exponent). Negative zero is written as `0.0`. A field tagged `omitempty` or `omitzero` treats `-0` as zero and omits it.
- Reading: integer fields accept any exact whole literal in range; other values error with the JSON path. Floats accept any number. Decimals and exponents are respelled to the typed form on normalize. Unknown fields are errors, except top-level `stamp`.
- A respelled number (`1` as `1.0`, or `0.000031` as `3.1E-5`) is `mixed` under the jq digest but still converts. YAML keeps number spellings node for node.

## Stamp

- Two digests, SHA-256 over the document without its `stamp`, written `sha256:<hex>`:
  - `RFC8785` via `github.com/gowebpki/jcs`
  - `jq -S .`: `C(doc)` above
- Top-level `stamp` on JSON (model and metadata):

```json
"stamp": {
  "digests": [
    {"canon": "RFC8785", "digest": "sha256:9cdc..."},
    {"canon": "jq -S .", "digest": "sha256:4c8a..."}
  ],
  "tool": "xdfkit 0.1.0"
}
```

```sh
# jq digest is over C(doc) as xdfkit wrote it (not raw jq -S reprint):
jq -r '.stamp.digests[] | select(.canon == "jq -S .") | .digest' file.json
xdfkit verify file.json
```

- `xdfkit verify file` prints `clean`, `edited`, `mixed`, `unknown`, or `unstamped`; exits 1 when not clean. `--status` prints only the word. `edited` loads without warning; `mixed` and `unknown` need a look.
- An edit is any value change, added or removed key, or reordered array. Whitespace and key order count under neither digest. Number respelling (including jq reprinting E as decimals) counts only under `jq -S .` (`mixed`).
- The stamp detects hand edits, not tampering.

### XDF stamp

- Digests cover the XDF view: model JSON from XDF elements alone (`xdf.Read` without metadata), without object keys (from titles). Excludes comments and stamp lines. Numeric `LABEL` lists are in the view as editable axis values. Objects sorted by uniqueid.
- Stored in the metadata file as `xdf.digests`. The XDF itself has no stamp line. A header description line starting with `xdfkit-stamp:` is left out of the view.
- A tuner subset (`model.md`) adds `xdfkit-subset: tuner sha256:<table>` to that description; the reader restores `provenance.subset`.

## Metadata file

Implemented in `xdf/meta.go` (`xdf.Meta`, `xdf.Read`).

- Written next to every XDF: `name.xdf` and `name.meta.json`. Stdout gets none. API: `ConvertResponse.Meta` / `ConvertRequest.Meta`.
- Contents: the difference between the model and the XDF view (residue, not the full model). KP residue stays out (`model.md`).

```json
{
  "model": {"categories": [...], "provenance": {...}},
  "objects": {
    "0x1": {"categories": [2], "id": "KFLDRQ2", "inverse": true, "key": "KFLDRQ2"}
  },
  "schema": "xdfkit-xdf-meta/1",
  "stamp": {...},
  "xdf": {
    "digests": [{"canon": "RFC8785", "digest": "sha256:..."}, {"canon": "jq -S .", "digest": "sha256:..."}]
  }
}
```

- `model`: JSON Merge Patch (RFC 7396) from the view without objects to the model without objects.
- `objects`: per object, keyed by XDF `uniqueid`, the merge patch from its view to the model object (omitted when empty). Typical residue: key, full id, comment, category ids, `inverse`, `vislevel`, `value.description`, display base, axis `backwards` / `header` / `signature`, add/subtract storage, precision capped at six digits.
- `xdf`: digests of the view. Own `stamp`.

### Reconstruction (`xdf.Read`)

- Digest matches: exact merge; XDF plus metadata reproduces the model.
- Digest differs (edited in TunerPro): warn; project takes the `model` patch; each object prefers XDF values and keeps metadata for what XDF cannot express. A warning names objects whose metadata fields were not applied.
- Objects only in metadata: dropped with a warning. New XDF objects: key from title.
- Metadata stamp mismatch: warn and use it anyway.
- No metadata: plain XDF view, provenance format `xdf`.

### XDF view

- Title -> id; description -> description; `CATEGORYMEM` -> categories.
- Cells from `EMBEDDEDDATA`; equation -> factor/offset (linear in X, or factor/X + offset; else X with a warning).
- `decimalpl` (default `DEFAULTS sigdigits`) -> precision; output type 3 -> base 16, else 10. A model base of 2 is written as output type 3. The metadata file keeps 2, which JSON and KP write as binary.
- Missing `mmedtypeflags` on a wider cell: endian from `DEFAULTS lsbfirst`, else little-endian.
- Missing `mmedaddress` -> address 0. Header `BASEOFFSET` is added to cell and axis addresses so the model holds file offsets. `min`/`max` kept only when they differ from the writer's invented range.
- Image axes: location present. A numeric `LABEL` list with one value per point is an editable axis, except `1..N` and `0..N-1`, which stay ordinal. Other label axes stay ordinal (dropped at <=1 label). Non-UTF-8 input read as Windows-1252.
- One `XDFCHECKSUM`: `pluginmoduleid` becomes `checksum.module` (braced lowercase GUID), `title` becomes `checksum.slot`, and `calculationmethod` becomes `checksum.index`. A module that is not a GUID, or a method that is not hex, warns and that element is unused. Further checksums warn. `checksum` sits outside `objects`, so it rides the `model` patch (`model.md`).

### Categories and alternates

One TunerPro table has one category and one equation. A map in several categories, or with an alternate (`model.md`), is one table per category and per alternate. Primary tables keep uniqueid `0x1` onward; extras get `xdfkit-fold: 0xPRIMARY` in the description. Metadata pairs only primaries. Read with metadata drops extras; without it they stay (`merge --smart` folds them).

### Live helpers (add / subtract)

For an unsigned 8/16/32-bit add or subtract axis that is not reciprocal, the writer emits a 1-column helper table at the axis address, linked with `embedinfo type="3"`:

- Subtract: last row `(2^bits - X) * factor + offset`; earlier rows `CELL(ROW()+1;0;FALSE) - factor * X`.
- Add: first row `factor * X + offset`; later rows `CELL(ROW()-1;0;FALSE) + factor * X`.

Rows numbered from 1. `--static-axes` writes static labels instead (needed for TunerPro before 5.00.8414). Signed, float, reciprocal add/subtract, and backwards use labels. The reader leaves helpers out of the model; the metadata file keeps the axis storage. Formulas: `kp-format.md`.

## Embedded block (not implemented)

Optional `--embed` would put the same payload as the metadata file in an XML comment after `XDFHEADER`. The metadata file remains the durable primary copy; a TunerPro save drops the comment. Not implemented.
