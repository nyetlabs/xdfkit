package main

import "strings"

// Synopses are shared by the top-level syntax and each command's help.
const (
	synConvert = `  xdfkit [convert] [-f json|yaml|kp|csv|xdf] [--template orig.kp] [-i image]
         [--meta file.meta.json] [--origin damos|a2l|handmade|detected]
         [--tuner categories.json] [--quiet] [-v|-vv|-vvv] [--force] input [output]`
	synVerify = `  xdfkit verify [--status] file.json|file.yaml...`
	synLint   = `  xdfkit lint -i image [--family me7|m3] [--rules RC01,RC02] [--json findings.json] input`
	synFix    = `  xdfkit fix -i image (-o output | -n) [--rules DS01,DS02] [--only ID,...]
             [--min-confidence high|medium|low] [--findings findings.json] input`
	synMerge = `  xdfkit merge [--smart] [--update] [--overwrite] [-n]
             [--description keep|fill|replace] [--comment keep|append|replace]
             [-f json|yaml|kp|xdf] [-i image] [--meta file] [--force]
             base [incoming] [output]`
	synDiff = `  xdfkit diff [--all] old new
  xdfkit diff --git [--all] [REV...] [-- PATH...]`
	synKpdiff  = `  xdfkit kpdiff [--all] [--bytes] [--byte-limit N] a.kp [b.kp]`
	synVersion = `  xdfkit version`
	synAlias   = `  xdfkit xdf2kp|kp2json|xdf2json|json2kp FILE...
  xdfkit kp2xdf [-i image] [-m] FILE...`
	synHelp = `  xdfkit help [command]`
)

var syntax = "usage:\n" + strings.Join([]string{
	synConvert, synVerify, synLint, synFix, synMerge, synDiff, synKpdiff, synVersion, synAlias, synHelp,
}, "\n\n") + "\n"

func helpText(syn, body string) string {
	return "usage:\n" + syn + "\n\n" + body
}

// usageText is a wrong invocation: the reason and the synopsis. The
// explanation in helpText is for help, not for a syntax error.
func usageText(syn, why string) string {
	return "xdfkit: " + why + "\nusage:\n" + syn + "\n"
}

var (
	helpConvert = helpText(synConvert, `Converts KP, A2L, DAMOS, WinOLS CSV, XDF, JSON and YAML. The input format
is detected. Output is -f, else the file extension (.yml is yaml), else json.

-f and -i take one hyphen. Longer options take two (--force). Options may
come before or after the files.

"-" reads stdin. Without an output file the result goes to stdout, except
KP, which needs a file. --force overwrites.

--template fills KP fields the model does not carry. -i is the flash image.
XDF output writes NAME.meta.json beside the file. --origin sets provenance.
--tuner keeps the maps named in a category table. The word convert is optional.

-v prints input detect/header facts on stderr. -vv adds a hex dump around a
KP parse fault (intern offsets are labeled). -vvv also dumps the file head.
`)
	helpVerify = helpText(synVerify, `Checks each digest in a JSON or YAML file's stamp and prints clean, edited,
mixed (the digests disagree), unknown or unstamped.

It exits 1 when a file is not clean. --status prints only that status word
and exits 0 when the file could be read.
`)
	helpLint = helpText(synLint, `Checks the KP file's image axes against the flash image and prints one line
per finding. --json also writes them as JSON ("-" for stdout). --rules
limits the report to those rules. It exits 1 when there are findings.
`)
	helpFix = helpText(synFix, `Applies findings that have a fix, high confidence by default, or those
chosen by --only, --rules and --min-confidence. --findings applies a
lint --json file instead of linting. -o - writes to stdout. -n only reports.
`)
	helpMerge = helpText(synMerge, `Folds incoming into base. A name match (the whole key, or the id when the
key is blank) updates that map. Its text is applied, and a moved address
is not appended.

With no mode flag the base layout stays. --update copies a detected address
and size. --overwrite replaces the matched map and keeps the base key and
id. --smart folds copies in each file first.

-n prints the report and writes nothing. --force replaces an existing
output file.
`)
	helpDiff = helpText(synDiff, `Prints the maps removed (-), changed (~) and added (+) between two
definitions. --git compares every changed model file in the repository,
by default HEAD against the working tree with untracked files, and lists
a change shared by several files once. --all lists every map on its own.

For git diff, set diff.NAME.command to "xdfkit diff --ext-diff" and give
the files the attribute diff=NAME.
`)
	helpKpdiff = helpText(synKpdiff, `Flattens decoded KP fields. One file prints path = value lines. Two files
print each field that changed and exit 1 when any remain.

--all includes container fields that usually differ. --bytes lists raw
byte offsets that differ, capped by --byte-limit (default 64; 0 means all).
`)
	helpVersion = helpText(synVersion, `Prints the version. xdfkit --version does the same.
`)
)
