# Test corpus

`ecu-corpus` (`github.com/nyetlabs/ecu-corpus`, private) supplies the OEM flash images and `categories.json` that xdfkit's tests read. It is the `ecu-corpus/` submodule (shallow, `update = none`). `refs/` holds the original KP, A2L, or DAMOS source of an origin `damos` or `a2l` definition. `api.TestRefsOracle` converts each A2L or DAMOS ref and checks object ids and addresses against that stem's definition. Handmade `defs/` JSON is not a reader oracle. The A2L and DAMOS readers also use the committed files in `testdata/a2l/` and `testdata/damos/`.

## What tests read

- `images/<part>/NAME.bin`. `<part>` is the part number with a trailing letter index removed (`8N0906018` for `8N0906018CH-0005`). A digit after that 9-character base stays (`0261208376`). Stem is `PART-VERSION` (optional `-label`); see the ecu-corpus README. Named from `testdata/archive/ecuxplot/images.tsv` (`internal/corpus.ArchiveImage`). `8N0906018CB` uses the bin in that archive: the corpus image of that part is different software.
- `categories.json` (schema 2: each category name maps to its map names; `model.md`), checked by `model.TestCorpusCategoryTable` against `model/categories.schema.json`.
- `corpus.tsv`. `internal/corpus.TestImages` checks every row's size and SHA-256 against `images/<part>/`. Lookups are by name or SHA-256.
- `refs/*.a2l` and `refs/*.dam`, with `defs/STEM.json` for origin `a2l` or `damos`. The compare is ids, addresses, origin, and the ref SHA-256.

Without a manifest those tests skip. `XDFKIT_REQUIRE_CORPUS=1` makes that a failure. CI sets it when it has the credential. Lint also has synthetic fixtures that need no corpus (`testdata/lint/cases.json`).

## Where the checkout is

`XDFKIT_CORPUS` if set, else `../ecu-corpus` when that directory has `corpus.tsv`, else `ecu-corpus/` at the module root.

```sh
make corpus        # submodule at its pinned commit
make corpus-bump   # submodule at the ecu-corpus head
```

## CI

`.github/workflows/build.yml` checks out `ecu-corpus/` with a short-lived token from the `nyetlabs-corpus-reader` GitHub App (organization variable `CORPUS_APP_CLIENT_ID`, secret `CORPUS_APP_KEY`), for the `ecu-corpus` URL only. Fork and Dependabot pull requests have no Actions secrets and skip. `.github/workflows/corpus-bump.yml` moves the submodule to the corpus head and opens a pull request. `release.yml` reuses the build and must pass `secrets: inherit`.
