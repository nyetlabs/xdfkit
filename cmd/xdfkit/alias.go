package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/pflag"
	"go.nyet.org/xdfkit/api"
)

// aliases are the names xdfkit answers to through a symlink: the input
// format each accepts and the format it writes. make build links them.
var aliases = map[string][2]string{
	"xdf2kp":   {api.XDF, api.KP},
	"kp2xdf":   {api.KP, api.XDF},
	"kp2json":  {api.KP, api.JSON},
	"xdf2json": {api.XDF, api.JSON},
	"json2kp":  {api.JSON, api.KP},
}

// conversionName is the XXX2YYY shape of an alias name. A link by such a
// name that isn't an alias is refused rather than run as plain xdfkit.
var conversionName = regexp.MustCompile(`^[a-z]+2[a-z]+$`)

// alias is the base name argv0 names, and whether it is an alias.
func alias(argv0 string) (string, bool) {
	name := strings.TrimSuffix(argv0[strings.LastIndexAny(argv0, `/\`)+1:], ".exe")
	_, ok := aliases[name]
	return name, ok
}

// aliasOpts are the options of an alias writing XDF: the flash image, and
// whether to write the metadata file.
type aliasOpts struct {
	image      []byte
	meta       bool
	staticAxes bool
}

// aliasUsage is the one-line synopsis of a quick converter.
func aliasUsage(name string) string {
	from, to := aliases[name][0], aliases[name][1]
	line := "usage: " + name + " "
	if to == api.XDF {
		line += "[-i image] [-m] [--static-axes] "
	}
	return line + "FILE." + from + "...\n"
}

// aliasHelp is the extended help for one quick converter.
func aliasHelp(name string) string {
	from, to := aliases[name][0], aliases[name][1]
	body := "Writes FILE." + to + " next to each input. An existing file is not replaced.\nRejects input of another format.\n"
	if from == api.XDF {
		body += "\nReads FILE.meta.json beside the input when it exists.\n"
	}
	if to == api.XDF {
		body += "\n-i is the flash image. -m also writes FILE.meta.json.\n"
	}
	if from == api.JSON && to == api.KP {
		body += "\nKP fields the model doesn't carry come from defaults.\n"
	}
	body += "\nA link of this name is the same as xdfkit " + name + ", and takes only these options.\n"
	return aliasUsage(name) + "\n" + body
}

// runAlias converts each file to the same name with the new extension, next
// to it. An existing file is never replaced. An XDF input reads
// NAME.meta.json beside it when present; XDF output writes one only with -m.
func runAlias(name string, args []string) int {
	from, to := aliases[name][0], aliases[name][1]
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, aliasHelp(name)) }
	version := fs.Bool("version", false, "print the version")
	var opt aliasOpts
	var image string
	if to == api.XDF {
		fs.StringVarP(&image, "image", "i", "", "flash image")
		fs.BoolVarP(&opt.meta, "write-meta", "m", false, "also write the metadata file")
		fs.BoolVar(&opt.staticAxes, "static-axes", false, "write subtract axes as labels from the image")
	}
	if isHelp(args) {
		fs.Usage()
		return 0
	}
	files, err := parse(fs, args)
	switch {
	case errors.Is(err, pflag.ErrHelp):
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "%s: %v\n%s", name, err, aliasUsage(name))
		return 2
	case *version:
		fmt.Println(api.Version)
		return 0
	case len(files) == 0:
		fmt.Fprintf(os.Stderr, "%s: missing file\n%s", name, aliasUsage(name))
		return 2
	}
	if image != "" {
		if opt.image, err = os.ReadFile(image); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			return 1
		}
	}
	rc := 0
	for _, in := range files {
		outs, err := aliasFile(name, in, from, to, opt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %s: %v\n", name, in, err)
			rc = 1
			continue
		}
		fmt.Printf("%s -> %s\n", in, strings.Join(outs, ", "))
	}
	return rc
}

func aliasFile(name, in, from, to string, opt aliasOpts) ([]string, error) {
	data, err := os.ReadFile(in)
	if err != nil {
		return nil, err
	}
	if got := api.Detect(data); got == api.YAML {
		return nil, fmt.Errorf("is not %s", from)
	} else if got != from {
		return nil, fmt.Errorf("is %s, not %s", got, from)
	}
	out := strings.TrimSuffix(in, filepath.Ext(in)) + "." + to
	outs := []string{out}
	if opt.meta {
		outs = append(outs, metaName(out))
	}
	for _, o := range outs {
		if _, err := os.Stat(o); err == nil {
			return nil, fmt.Errorf("%s exists; not replacing it", o)
		}
	}
	req := api.ConvertRequest{To: to, Name: filepath.Base(in), Title: xdfTitle(to, out), Image: opt.image, StaticAxes: opt.staticAxes}
	if from == api.XDF {
		if req.Meta, err = readMeta(in); err != nil {
			return nil, err
		}
	}
	b, resp, err := api.Convert(data, req)
	for _, w := range resp.Warnings {
		fmt.Fprintf(os.Stderr, "%s: warning: %s: %s\n", name, in, w)
	}
	if err != nil {
		return nil, err
	}
	if !opt.meta {
		resp.Meta = nil
	}
	return outs, writeConverted(out, b, resp.Meta, false)
}
