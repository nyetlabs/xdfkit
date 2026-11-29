package main

import "strings"

// Synopses are shared by the top-level syntax and each command's help.
const (
	synConvert = `  xdfkit [convert] [-f json|yaml|kp|csv|xdf] [--template orig.kp] [-i image]
         [--meta file.meta.json] [--origin damos|a2l|handmade|detected]
         [--tuner categories.json] [--quiet] [--force] input [output]`
	synVerify = `  xdfkit verify [--status] file.json|file.yaml...`
	synLint   = `  xdfkit lint -i image [--family me7|m3] [--rules RC01,RC02] [--json findings.json] input`
	synFix    = `  xdfkit fix -i image (-o output | -n) [--rules DS01,DS02] [--only ID,...]
             [--min-confidence high|medium|low] [--findings findings.json] input`
	synMerge = `  xdfkit merge [--smart] [--update] [--overwrite] [-n]
             [--description keep|fill|replace] [--comment keep|append|replace]
             [-f json|yaml|kp|xdf] [-i image] [--meta file] [--force]
             base [incoming] [output]`
	synKpdiff  = `  xdfkit kpdiff [--all] [--bytes] [--byte-limit N] a.kp [b.kp]`
	synVersion = `  xdfkit version`
	synAlias   = `  xdfkit xdf2kp|kp2json|xdf2json|json2kp FILE...
  xdfkit kp2xdf [-i image] [-m] FILE...`
	synHelp = `  xdfkit help [command]`
)

var syntax = "usage:\n" + strings.Join([]string{
	synConvert, synVerify, synLint, synFix, synMerge, synKpdiff, synVersion, synAlias, synHelp,
}, "\n") + "\n"

func helpText(syn, body string) string {
	return "usage:\n" + syn + "\n\n" + body
}

var (
	helpConvert = helpText(synConvert, `A single hyphen is for single-letter options, which also have long names:
-f --format, -i --image, -o --output, -n --dry-run, -m --write-meta.
Long options take two hyphens. Options may come before or after the files.

Converts between KP, A2L, DAMOS, WinOLS CSV, XDF and the model JSON or YAML;
the input format is detected from the contents, the output format comes from
-f, else the output extension (.yml is yaml), else json. YAML is the model
JSON in YAML syntax, with the same typed numbers and stamp. Input "-" reads
stdin; output other than KP without an output file goes to stdout. Existing
output files are not overwritten unless --force is given. KP output from JSON
or YAML fills the KP fields the model doesn't carry from --template (the KP
file the JSON came from reproduces it), else from defaults. CSV (-f csv) is
the WinOLS map-list CSV (semicolon, Latin-1). With -i, CSV appends scanned
cell extremes (Value min/max and Value min*1/max*1); JSON gets an extremes
object per map. XDF output is TunerPro's format; -i sets the file region.
"subtract" axes are live helper tables; --static-axes writes them as labels
from the image instead (TunerPro before 5.00.8414). The definition title is
the output file's name. An XDF output file comes with its metadata file,
NAME.meta.json next to NAME.xdf, holding what XDF can't express. XDF input
reads the metadata file given by --meta, else NAME.meta.json next to it if
it exists; with it, an XDF unchanged since it was written converts back to
the definition exactly, and edits made to it are reported. --origin records
where a KP, XDF or CSV input's definitions came from in the model's
provenance: damos or a2l (exported from Bosch data), handmade (made by hand;
the default, unless an XDF's metadata file has another) or detected (found in
the image by a program such as me7info). --tuner keeps only the maps named
in a category table (schema 2: each category name maps to its map names)
and the objects their axes point at, filed under the table's categories.
The word convert is optional.
`)
	helpVerify = helpText(synVerify, `verify checks each digest in a JSON or YAML file's stamp (RFC 8785 and jq -S .)
and prints clean, edited, mixed (the digests disagree), unknown or unstamped.
It exits 1 when a file is not clean. --status prints only that status word
and exits 0 when the file could be read.
`)
	helpLint = helpText(synLint, `lint checks the KP file's image axes against the flash image and prints one
line per finding; --json also writes them as JSON ("-" for stdout). --rules
limits the report to those rules. It exits 1 when there are findings.
`)
	helpFix = helpText(synFix, `fix applies the findings that have a fix: by default those of high confidence,
or those chosen by --only, --rules and --min-confidence. With --findings it
applies the fixes in a (possibly edited) lint --json file instead of linting.
-o - writes to stdout; -n only reports.
`)
	helpMerge = helpText(synMerge, `merge folds incoming into base. A name match (the whole key, or the id when
the key is blank) consumes the incoming map: text is applied and a moved
address is not appended. With no mode flag the base layout stays.
--description and --comment set that text; the default is keep. --update
copies detected layout (address, shape, size, cell bits and signed, image
axis address and bits), fills an empty description, appends a comment, and
reports generator defaults it did not copy. --overwrite replaces the matched
map and still keeps the base key and id. --smart folds copies in each file
first: the same display with another category becomes one map in both
categories, and another unit becomes an alternate. One file with --smart
only folds that file. -n prints the report and writes nothing. --force only
replaces an existing output file. XDF input reads NAME.meta.json beside each
file; --meta overrides the base file's.
`)
	helpKpdiff = helpText(synKpdiff, `kpdiff flattens decoded KP fields for sweep comparison. One file prints
path = value lines. Two files print each field that changed (a -> b) and
exit 1 when any remain after the noise filter. Container noise (filename,
headerLen, endOffset, fixedHeader, headerBody, trailing) is skipped unless
--all. --bytes also lists raw byte offsets that differ, capped by
--byte-limit (default 64; 0 means all).
`)
	helpVersion = helpText(synVersion, `Prints the version. xdfkit --version does the same.
`)
)
