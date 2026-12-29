# xdfkit

A command-line converter between ECU map definition formats: WinOLS map packs (KP), A2L, DAMOS, TunerPro XDF, WinOLS CSV, JSON and YAML. It also finds and fixes common axis mistakes in KP files by checking them against the flash image.

## Install

Download the archive for your system from the [releases page](https://github.com/nyetlabs/xdfkit/releases) and put `xdfkit` (`xdfkit.exe` on Windows) on your path. With Go installed:

```sh
go install go.nyet.org/xdfkit/cmd/xdfkit@latest
```

From a source checkout on macOS or Linux, this installs `xdfkit` and its quick converters to `/usr/local/lib/xdfkit`, linked from `/usr/local/bin` (`PREFIX`, `LIBDIR` and `BINDIR` change that; `sudo make uninstall` removes them):

```sh
make build && sudo make install
```

On Windows, `make build` writes `build\xdfkit.exe` and a `.cmd` shim for each quick converter. Without `make`, run `build.bat` from cmd. It writes `build\xdfkit.exe`.

## Formats

| Format | Read | Write | Notes |
| --- | --- | --- | --- |
| WinOLS KP | yes | yes | Converts back unchanged |
| A2L | yes | | ASAM MCD-2 MC text |
| DAMOS `.dam` | yes | | ASAP2DAM text |
| TunerPro XDF | yes | yes | Converts back unchanged with its `.meta.json` |
| JSON, YAML | yes | yes | Editable by hand; edits are detected |
| CSV map list | yes | yes | WinOLS map list, for spreadsheets |

## Usage

```sh
xdfkit -f xdf -i image.bin in.kp out.xdf    # KP to XDF, plus out.meta.json
xdfkit --template in.kp out.xdf back.kp     # XDF back to KP
xdfkit lint -i image.bin in.kp              # report axis mistakes
xdfkit fix -i image.bin -o fixed.kp in.kp   # fix them
xdfkit merge --update golden.json located.json out.json
xdfkit -f csv in.kp                         # WinOLS map-list CSV
xdfkit -f csv -i image.bin in.kp            # map-list plus scanned cell extremes
xdfkit -f json -i image.bin in.kp out.json  # JSON with per-object extremes
xdfkit in.kp out.json                       # KP to JSON (or out.yaml)
xdfkit diff old.json new.json               # which maps changed
xdfkit verify out.json                      # has it been edited by hand?
```

The input format is detected from the file. The output format comes from `-f`, else the output file's extension (`.yml` is yaml), else json.

Options of one letter take one hyphen (`-f`). Longer ones take two (`--force`). Existing files are not overwritten without `--force`. `-v` / `-vv` / `-vvv` print convert diagnostics on stderr (detect/header, then a hex window around a KP parse fault, then the file head).

`-i` is the flash image. Subtract axes in an XDF are live helper tables. `--static-axes` writes them as labels from the image, for TunerPro before 5.00.8414.

`--origin` records where a KP, XDF or CSV definition came from: `damos`, `a2l`, `handmade` or `detected`. `--tuner` keeps only the maps named in a category table, and the objects their axes point at.

`xdfkit -h` prints the command syntax. `xdfkit help COMMAND` and that command's `--help` print the command. A wrong invocation prints the reason and the usage line.

`xdfkit merge` folds a second definition into the first: `--update` copies a corrected address and size and leaves conversions and labels in place (`docs/design.md`).

`xdfkit diff` lists the maps removed, changed and added between two definitions. `xdfkit diff --git [REV...]` does that for every changed definition in a git repository, and `xdfkit help diff` shows how to use it as a `git diff` driver.

### Quick converters

`xdfkit kp2xdf FILE...` (and `xdf2kp`, `kp2json`, `xdf2json`, `json2kp`) converts each file named to the same name with the new extension, next to it. It never replaces an existing file and rejects input of another format. `kp2xdf` takes `-i image` (the flash image, as above) and `-m`, which also writes `.meta.json`; without it the XDF doesn't convert back exactly. Archives include them as commands of their own: links to `xdfkit`, or `.cmd` files on Windows.

```sh
kp2xdf *.kp       # a.kp -> a.xdf, b.kp -> b.xdf
kp2xdf -m a.kp    # a.kp -> a.xdf, a.meta.json
xdf2kp a.xdf      # a.xdf -> a.kp (reads a.meta.json if present)
kp2json a.kp      # a.kp -> a.json
xdf2json a.xdf    # a.xdf -> a.json (reads a.meta.json if present)
json2kp a.json    # a.json -> a.kp (KP-only fields from defaults)
```

With `go install`, make the links yourself, for example `ln -s xdfkit kp2xdf` in the same directory.

### Converting back

Converting to another format and back gives the original definition. Keep `out.meta.json` next to `out.xdf`: it holds what XDF can't, and TunerPro ignores it. An XDF edited in TunerPro still converts back, and the edits are listed as warnings.

```mermaid
flowchart LR
  kp["in.kp"] --> xdf["out.xdf +<br/>out.meta.json"]
  tp["edit in TunerPro"] --> xdf
  xdf --> kp2["back.kp"]
  kp -. "--template" .-> kp2
```

## Fixing KP files

`xdfkit lint` checks a KP file (or another definition) against the image it was made for and lists the problems. `xdfkit fix` writes a corrected copy, with only the fixes it is sure of.

```mermaid
flowchart LR
  kp["in.kp + image.bin"] --> lint["xdfkit lint"]
  lint --> list["list of problems"]
  kp --> fix["xdfkit fix"]
  fix --> out["fixed.kp"]
```

It finds:

- Axes that show the wrong axis points in WinOLS. The clear cases are fixed.
- ME7 maps and axis tables stored at the wrong address or size. These are fixed only with `--min-confidence low` or `--only`.
- Axes whose values make no sense, usually a wrong address or size. These are only listed.
- Out-of-date map end addresses. These are fixed.
- Maps whose data spans share a byte. These are only listed.

## Sending a file

Use the [submission form](https://github.com/nyetlabs/xdfkit/issues/new?template=kp.yml) to request KP support.

Send these:

- The full WinOLS version from **Help -> About**.
- xdfkit version from `xdfkit --version` or a git commit hash.
- The JSON export from WinOLS. Name the file so the version is in it, for example `project-ols5.92.json`.

## Status

Under heavy development, aimed at a first usable release.

## Licence

LGPL-3.0-or-later. See `COPYING.LESSER` and `COPYING`. Developer notes: `DEVELOPER.md`.
