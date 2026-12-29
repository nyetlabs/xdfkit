// Command xdfkit converts map definitions. So far it reads and writes WinOLS KP
// files, WinOLS map-list CSV, the canonical model JSON or YAML (docs/model.md)
// and TunerPro XDF with its metadata file.
package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"go.nyet.org/xdfkit/api"
	"go.nyet.org/xdfkit/canon"
	"go.nyet.org/xdfkit/kp"
	"go.nyet.org/xdfkit/lint"
)

// errUsage means the command already printed its usage line. The process exits 2.
var errUsage = errors.New("usage")

// command is one xdfkit subcommand and the help printed for it.
type command struct {
	run  func([]string) error
	help string
}

func main() {
	log := func(err error) {
		switch {
		case errors.Is(err, pflag.ErrHelp):
			os.Exit(0)
		case errors.Is(err, errUsage):
			os.Exit(2)
		default:
			fmt.Fprintln(os.Stderr, "xdfkit:", err)
			os.Exit(1)
		}
	}
	if name, ok := alias(os.Args[0]); ok {
		os.Exit(runAlias(name, os.Args[1:]))
	} else if conversionName.MatchString(name) {
		fmt.Fprintf(os.Stderr, "%s: not an xdfkit conversion; the links are %s\n", name, strings.Join(slices.Sorted(maps.Keys(aliases)), ", "))
		os.Exit(2)
	}
	if err := dispatch(os.Args[1:]); err != nil {
		log(err)
	}
}

// commands are the named subcommands. convert is also the default when the
// first argument is not one of these.
var commands = map[string]command{
	"convert": {convert, helpConvert},
	"verify":  {verify, helpVerify},
	"lint":    {lintCmd, helpLint},
	"fix":     {fix, helpFix},
	"merge":   {mergeCmd, helpMerge},
	"diff":    {diffCmd, helpDiff},
	"kpdiff":  {kpdiff, helpKpdiff},
	"version": {versionCmd, helpVersion},
}

// dispatch runs one invocation. No arguments, or --help, -h or help with no
// subcommand, prints the syntax. A subcommand's own help is printed for
// --help, -h or help. A wrong invocation prints the usage line and the reason.
func dispatch(args []string) error {
	if len(args) > 0 {
		if _, ok := aliases[args[0]]; ok {
			os.Exit(runAlias(args[0], args[1:]))
		}
		if args[0] == "--version" {
			args = append([]string{"version"}, args[1:]...)
		}
		if args[0] == "help" {
			return helpCommand(args[1:])
		}
		if c, ok := commands[args[0]]; ok {
			if isHelp(args[1:]) {
				return printHelp(c.help, nil)
			}
			return c.run(args[1:])
		}
	}
	if len(args) == 0 {
		return printHelp(syntax, errUsage)
	}
	if isHelp(args) {
		return printHelp(syntax, nil)
	}
	return convert(args)
}

// helpCommand prints the syntax, or one command's help when named.
func helpCommand(args []string) error {
	if len(args) == 0 || (len(args) == 1 && isHelpToken(args[0])) {
		return printHelp(syntax, nil)
	}
	if len(args) == 1 {
		if c, ok := commands[args[0]]; ok {
			return printHelp(c.help, nil)
		}
		if _, ok := aliases[args[0]]; ok {
			return printHelp(aliasHelp(args[0]), nil)
		}
		fmt.Fprintf(os.Stderr, "xdfkit: unknown command %q\n", args[0])
	}
	return printHelp(syntax, errUsage)
}

func printHelp(text string, err error) error {
	fmt.Fprint(os.Stderr, text)
	return err
}

func isHelpToken(a string) bool {
	return a == "help" || a == "-h" || a == "--help"
}

// isHelp reports whether args asks for help. A "--" ends the search, so a
// file named help can be passed after it.
func isHelp(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if isHelpToken(a) {
			return true
		}
	}
	return false
}

func newFlags(name, help string) *pflag.FlagSet {
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, help) }
	return fs
}

func usageErr(syn, why string) error {
	fmt.Fprint(os.Stderr, usageText(syn, why))
	return errUsage
}

// parse parses options anywhere among the arguments and returns the others.
// One hyphen is for single-letter options only: a long option spelled with
// one (-force) is an error naming the right spelling, since pflag would
// read it as -f orce.
func parse(fs *pflag.FlagSet, args []string) ([]string, error) {
	for _, a := range args {
		if a == "--" {
			break
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(a, "-"), "=")
		if len(a) > 2 && a[0] == '-' && a[1] != '-' && (fs.Lookup(name) != nil || name == "help" || name == "version") {
			return nil, fmt.Errorf("%s: long options take two hyphens: --%s", a, name)
		}
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return fs.Args(), nil
}

func list(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func versionCmd(args []string) error {
	fs := newFlags("version", helpVersion)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usageErr(synVersion, "unexpected argument")
	}
	fmt.Println(api.Version)
	return nil
}

func lintCmd(args []string) error {
	fs := newFlags("lint", helpLint)
	image := fs.StringP("image", "i", "", "flash image")
	family := fs.String("family", "", "ECU family: me7 or m3 (default: from the image)")
	rules := fs.String("rules", "", "comma-separated rules to report (default: all)")
	jsonOut := fs.String("json", "", "also write the findings as JSON to this file")
	force := fs.Bool("force", false, "overwrite an existing JSON file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	switch {
	case *image == "":
		return usageErr(synLint, "missing -i image")
	case len(pos) != 1:
		return usageErr(synLint, "expected one input file")
	}
	data, err := readInput(pos[0])
	if err != nil {
		return err
	}
	img, err := os.ReadFile(*image)
	if err != nil {
		return err
	}
	resp, err := api.Lint(data, api.LintRequest{Image: img, Family: *family, Rules: list(*rules)})
	warn(pos[0], resp.Warnings)
	if err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	if *jsonOut != "" {
		b, err := canon.Marshal(resp)
		if err != nil {
			return err
		}
		if err := writeOutput(*jsonOut, b, *force); err != nil {
			return err
		}
	}
	if *jsonOut != "-" {
		fmt.Printf("%s: family %s (%s), %d findings\n", pos[0], resp.Family, resp.FamilySource, len(resp.Findings))
		printFindings(os.Stdout, resp.Findings)
	}
	if len(resp.Findings) > 0 {
		os.Exit(1)
	}
	return nil
}

func fix(args []string) error {
	fs := newFlags("fix", helpFix)
	image := fs.StringP("image", "i", "", "flash image")
	family := fs.String("family", "", "ECU family: me7 or m3 (default: from the image)")
	out := fs.StringP("output", "o", "", "output file")
	rules := fs.String("rules", "", "comma-separated rules to apply")
	only := fs.String("only", "", "comma-separated finding IDs to apply")
	minConf := fs.String("min-confidence", "", "lowest confidence to apply (default high)")
	findings := fs.String("findings", "", "apply the fixes in this lint --json file")
	dry := fs.BoolP("dry-run", "n", false, "report what would be fixed without writing")
	force := fs.Bool("force", false, "overwrite an existing output file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(pos) != 1:
		return usageErr(synFix, "expected one input file")
	case *out != "" && *dry:
		return usageErr(synFix, "-o and -n together")
	case *out == "" && !*dry:
		return usageErr(synFix, "need -o output or -n")
	case *image == "" && *findings == "":
		return usageErr(synFix, "need -i image or --findings")
	}
	data, err := readInput(pos[0])
	if err != nil {
		return err
	}
	req := api.FixRequest{
		LintRequest: api.LintRequest{Family: *family},
		Rules:       list(*rules), Only: list(*only), MinConfidence: *minConf,
	}
	if *image != "" {
		if req.Image, err = os.ReadFile(*image); err != nil {
			return err
		}
	}
	if *findings != "" {
		b, err := readInput(*findings)
		if err != nil {
			return err
		}
		var lr api.LintResponse
		if err := canon.Unmarshal(b, &lr); err != nil {
			return fmt.Errorf("%s: %w", *findings, err)
		}
		min := *minConf
		if min == "" {
			min = lint.None
		}
		req.Findings = lint.Select(lr.Findings, req.Rules, req.Only, min)
		if req.Findings == nil {
			req.Findings = []lint.Finding{}
		}
	}
	b, resp, err := api.Fix(data, req)
	warn(pos[0], resp.Warnings)
	if err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	fmt.Fprintf(os.Stderr, "%s: %d fixes: %s\n", pos[0], len(resp.Applied), strings.Join(resp.Applied, " "))
	if len(resp.Remaining) > 0 {
		fmt.Fprintf(os.Stderr, "%s: %d findings remain:\n", pos[0], len(resp.Remaining))
		printFindings(os.Stderr, resp.Remaining)
	}
	if *dry {
		return nil
	}
	return writeOutput(*out, b, *force)
}

func printFindings(w io.Writer, fs []lint.Finding) {
	for _, f := range fs {
		maps := make([]string, len(f.Maps))
		for i, m := range f.Maps {
			n := m.ID
			if n == "" {
				n = strconv.Quote(m.Name)
			}
			if m.Axis != "" {
				n += "/" + m.Axis
			}
			maps[i] = n
		}
		fmt.Fprintf(w, "%s %s: %s; %s\n", f.ID, f.Confidence, f.Message, strings.Join(maps, " "))
	}
}

func warn(name string, ws []string) {
	for _, w := range ws {
		fmt.Fprintf(os.Stderr, "xdfkit: warning: %s: %s\n", name, w)
	}
}

func mergeCmd(args []string) error {
	fs := newFlags("merge", helpMerge)
	smart := fs.Bool("smart", false, "fold copies into categories or alternates")
	update := fs.Bool("update", false, "copy detected layout from incoming")
	overwrite := fs.Bool("overwrite", false, "replace a matched map")
	dry := fs.BoolP("dry-run", "n", false, "print the report and write nothing")
	desc := fs.String("description", "", "description policy: keep, fill or replace")
	comment := fs.String("comment", "", "comment policy: keep, append or replace")
	format := fs.StringP("format", "f", "", "output format: json, yaml, kp or xdf")
	image := fs.StringP("image", "i", "", "flash image, for XDF output")
	staticAxes := fs.Bool("static-axes", false, "write subtract axes as labels from the image")
	meta := fs.String("meta", "", "metadata file of the base XDF (default: NAME.meta.json next to it)")
	force := fs.Bool("force", false, "overwrite an existing output file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(pos) < 1:
		return usageErr(synMerge, "missing base file")
	case len(pos) > 3:
		return usageErr(synMerge, "too many arguments")
	case len(pos) == 1 && !*smart:
		return usageErr(synMerge, "missing incoming file")
	}
	basePath, inPath, out := pos[0], "", ""
	if len(pos) >= 2 {
		inPath = pos[1]
	}
	if len(pos) == 3 {
		out = pos[2]
	}
	data, err := readInput(basePath)
	if err != nil {
		return err
	}
	if *format == "" {
		*format = strings.TrimPrefix(filepath.Ext(out), ".")
		switch *format {
		case "":
			*format = api.JSON
		case "yml":
			*format = api.YAML
		}
	}
	if *format == api.KP && out == "" && !*dry {
		return errors.New("kp output needs an output file")
	}
	name := filepath.Base(basePath)
	if basePath == "-" {
		name = ""
	}
	req := api.MergeRequest{
		To: *format, Name: name, Title: xdfTitle(*format, out),
		Smart: *smart, Update: *update, Overwrite: *overwrite,
		Description: *desc, Comment: *comment, StaticAxes: *staticAxes,
	}
	if *image != "" {
		if req.Image, err = os.ReadFile(*image); err != nil {
			return err
		}
	}
	if *meta != "" {
		req.Meta, err = os.ReadFile(*meta)
	} else if basePath != "-" && api.Detect(data) == api.XDF {
		req.Meta, err = readMeta(basePath)
	}
	if err != nil {
		return err
	}
	if inPath != "" {
		req.Incoming, err = readInput(inPath)
		if err != nil {
			return err
		}
		if inPath != "-" {
			req.IncomingName = filepath.Base(inPath)
			if api.Detect(req.Incoming) == api.XDF {
				req.IncomingMeta, err = readMeta(inPath)
				if err != nil {
					return err
				}
			}
		}
	}
	b, resp, err := api.Merge(data, req)
	warn(basePath, resp.Warnings)
	if err != nil {
		return fmt.Errorf("%s: %w", basePath, err)
	}
	for _, a := range resp.Actions {
		line := a.Action
		if a.Key != "" {
			line += "\t" + a.Key
		}
		if a.Field != "" {
			line += "\t" + a.Field
		}
		fmt.Fprintln(os.Stderr, line)
	}
	if *dry {
		return nil
	}
	if out == "" {
		out = "-"
	}
	return writeConverted(out, b, resp.Meta, *force)
}

func convert(args []string) error {
	fs := newFlags("xdfkit", helpConvert)
	format := fs.StringP("format", "f", "", "output format: json, yaml, kp, csv or xdf")
	force := fs.Bool("force", false, "overwrite an existing output file")
	template := fs.String("template", "", "KP file supplying the fields the model doesn't carry")
	image := fs.StringP("image", "i", "", "flash image, for CSV scan columns, JSON extremes, and XDF")
	staticAxes := fs.Bool("static-axes", false, "write subtract axes as labels from the image")
	meta := fs.String("meta", "", "metadata file of the XDF input (default: NAME.meta.json next to it)")
	origin := fs.String("origin", "", "where a KP or XDF input's definitions came from: damos, a2l, handmade or detected")
	tuner := fs.String("tuner", "", "category table: keep only its maps and their axes")
	quiet := fs.Bool("quiet", false, "suppress warnings")
	var verbose int
	addVerbose(fs, &verbose)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(pos) < 1:
		return usageErr(synConvert, "missing input file")
	case len(pos) > 2:
		return usageErr(synConvert, "too many arguments")
	}
	in, out := pos[0], ""
	if len(pos) == 2 {
		out = pos[1]
	}
	if *format == "" {
		*format = strings.TrimPrefix(filepath.Ext(out), ".")
		switch *format {
		case "":
			*format = api.JSON
		case "yml":
			*format = api.YAML
		}
	}

	if *format == api.KP && out == "" {
		return errors.New("kp output needs an output file")
	}
	data, err := readInput(in)
	if err != nil {
		return err
	}
	logConvertStart(os.Stderr, in, data, verbose)
	name := filepath.Base(in)
	if in == "-" {
		name = ""
	}
	req := api.ConvertRequest{To: *format, Name: name, Origin: *origin, Title: xdfTitle(*format, out), StaticAxes: *staticAxes}
	if *template != "" {
		if req.Template, err = os.ReadFile(*template); err != nil {
			return err
		}
	}
	if *image != "" {
		if req.Image, err = os.ReadFile(*image); err != nil {
			return err
		}
	}
	if *tuner != "" {
		if req.Tuner, err = os.ReadFile(*tuner); err != nil {
			return err
		}
	}
	if *meta != "" {
		req.Meta, err = os.ReadFile(*meta)
	} else if in != "-" && api.Detect(data) == api.XDF {
		req.Meta, err = readMeta(in)
	}
	if err != nil {
		return err
	}
	b, resp, err := api.Convert(data, req)
	if !*quiet {
		warn(in, resp.Warnings)
	}
	if err != nil {
		logConvertErr(os.Stderr, data, err, verbose)
		return fmt.Errorf("%s: %w", in, err)
	}
	if out == "" {
		out = "-"
	}
	return writeConverted(out, b, resp.Meta, *force)
}

// metaName is the metadata file next to an XDF: NAME.meta.json for NAME.xdf.
func metaName(xdf string) string {
	return strings.TrimSuffix(xdf, filepath.Ext(xdf)) + ".meta.json"
}

// readMeta reads the metadata file next to an XDF, or nil if there is none.
func readMeta(xdf string) ([]byte, error) {
	b, err := os.ReadFile(metaName(xdf))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// xdfTitle is the definition title of XDF output to a file: the file's name.
func xdfTitle(format, out string) string {
	if format != api.XDF || out == "" || out == "-" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(out), filepath.Ext(out))
}

// writeConverted writes the output and, unless it goes to stdout, the
// metadata file next to it.
func writeConverted(out string, b, meta []byte, force bool) error {
	if meta == nil || out == "-" {
		return writeOutput(out, b, force)
	}
	if _, err := os.Stat(metaName(out)); err == nil && !force {
		return fmt.Errorf("%s exists (use --force)", metaName(out))
	}
	if err := writeOutput(out, b, force); err != nil {
		return err
	}
	return writeOutput(metaName(out), meta, force)
}

func kpdiff(args []string) error {
	fs := newFlags("kpdiff", helpKpdiff)
	all := fs.Bool("all", false, "include container noise fields")
	bytesFlag := fs.Bool("bytes", false, "also list raw byte offsets that differ")
	byteLimit := fs.Int("byte-limit", 64, "max byte diffs to print; 0 means all")
	files, err := parse(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(files) < 1:
		return usageErr(synKpdiff, "missing file")
	case len(files) > 2:
		return usageErr(synKpdiff, "too many files")
	}
	raw := make([][]byte, len(files))
	flat := make([]map[string]string, len(files))
	for i, name := range files {
		raw[i], err = readInput(name)
		if err != nil {
			return err
		}
		f, err := kp.Parse(raw[i])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		flat[i], err = kp.Flat(f)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if len(files) == 1 {
		for _, k := range slices.Sorted(maps.Keys(flat[0])) {
			fmt.Printf("%s = %s\n", k, flat[0][k])
		}
		return nil
	}
	diffs := kp.Diff(flat[0], flat[1], *all)
	for _, d := range diffs {
		a, b := d.A, d.B
		if a == "" {
			a = "<missing>"
		}
		if b == "" {
			b = "<missing>"
		}
		fmt.Printf("%s: %s -> %s\n", d.Path, a, b)
	}
	if *bytesFlag {
		for _, line := range kp.ByteDiff(raw[0], raw[1], *byteLimit) {
			fmt.Println(line)
		}
	}
	if len(diffs) > 0 {
		os.Exit(1)
	}
	return nil
}

func verify(args []string) error {
	fs := newFlags("verify", helpVerify)
	statusOnly := fs.Bool("status", false, "print only the status word")
	files, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return usageErr(synVerify, "missing file")
	}
	bad := false
	for _, name := range files {
		data, err := readInput(name)
		if err != nil {
			return err
		}
		v, err := api.Verify(data)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if *statusOnly {
			fmt.Println(v.Status)
		} else {
			fmt.Printf("%s: %s\n", name, v)
		}
		bad = bad || v.Status != "clean"
	}
	if bad && !*statusOnly {
		os.Exit(1)
	}
	return nil
}

func readInput(name string) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(name)
}

func writeOutput(name string, b []byte, force bool) error {
	if name == "-" {
		_, err := os.Stdout.Write(b)
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	w, err := os.OpenFile(name, flags, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists (use --force)", name)
	} else if err != nil {
		return err
	}
	if _, err := w.Write(b); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
