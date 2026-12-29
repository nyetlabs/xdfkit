package main

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.nyet.org/xdfkit/api"
	"go.nyet.org/xdfkit/model"
)

func diffCmd(args []string) error {
	if len(args) > 0 && args[0] == "--ext-diff" {
		return extDiff(args[1:])
	}
	var paths []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, paths = args[:i], args[i+1:]
	}
	fs := newFlags("diff", helpDiff)
	all := fs.Bool("all", false, "list every map on its own")
	repo := fs.Bool("git", false, "compare the changed definitions in a git repository")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *repo {
		return gitDiff(pos, paths, *all)
	}
	if pos = append(pos, paths...); len(pos) != 2 {
		return usageErr(synDiff, "need two files")
	}
	var in [2]api.DiffInput
	for i, name := range pos {
		if in[i], err = diffInput(name); err != nil {
			return err
		}
	}
	d, ws, err := api.Diff(in[0], in[1])
	warn(pos[1], ws)
	if err != nil {
		return err
	}
	fmt.Print(d.Text(*all))
	return nil
}

func diffInput(name string) (api.DiffInput, error) {
	data, err := readInput(name)
	in := api.DiffInput{Data: data}
	if err == nil && name != "-" {
		in.Name = filepath.Base(name)
		if api.Detect(data) == api.XDF {
			in.Meta, err = readMeta(name)
		}
	}
	return in, err
}

func stem(path string) string { return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) }

// extDiff is git's external diff driver: path old-file old-hex old-mode
// new-file new-hex new-mode [new-path meta]. An unmerged path comes alone.
func extDiff(args []string) error {
	switch len(args) {
	case 1:
		fmt.Printf("%s  unmerged\n\n", args[0])
		return nil
	case 7, 9:
	default:
		return usageErr(synDiff, "--ext-diff needs git's diff arguments")
	}
	var in [2]api.DiffInput
	for i, f := range []string{args[1], args[4]} {
		in[i].Name = args[0]
		if f == os.DevNull || f == "/dev/null" {
			continue
		}
		var err error
		if in[i].Data, err = os.ReadFile(f); err != nil {
			return err
		}
	}
	d, _, err := api.Diff(in[0], in[1])
	if err != nil {
		fmt.Println(err)
		return plainDiff(args[1], args[4])
	}
	d.Name = stem(args[0])
	if len(args) == 9 {
		d.Name += " -> " + stem(args[7])
	}
	fmt.Println(d.Text(false))
	return nil
}

func plainDiff(a, b string) error {
	cmd := exec.Command("git", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--", a, b)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Run()
	if e := (*exec.ExitError)(nil); errors.As(err, &e) && e.ExitCode() == 1 {
		return nil
	}
	return err
}

func git(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()+" "+err.Error()))
	}
	return out, nil
}

func fields(b []byte) []string {
	if s := strings.TrimSuffix(string(b), "\x00"); s != "" {
		return strings.Split(s, "\x00")
	}
	return nil
}

func isDoc(path string) bool {
	return slices.Contains([]string{".json", ".yaml", ".yml"}, strings.ToLower(filepath.Ext(path)))
}

// gitSide is one side of a changed file: a blob id, or a work tree path.
type gitSide struct{ id, path string }

func gitDiff(revs, paths []string, all bool) error {
	if len(revs) == 0 {
		revs = []string{"HEAD"}
	}
	top, err := git(nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	root := strings.TrimSpace(string(top))
	diff := func(opts []string, paths ...string) ([]byte, error) {
		return git(nil, slices.Concat([]string{"diff", "--no-ext-diff"}, opts, revs, []string{"--"}, paths)...)
	}
	raw, err := diff([]string{"--raw", "-z", "--no-abbrev"}, paths...)
	if err != nil {
		return err
	}
	type change struct {
		s    [2]gitSide
		data [2][]byte
	}
	var changes []change
	f := fields(raw)
	for len(f) >= 2 {
		// :oldmode newmode oldid newid status
		h := strings.Fields(f[0])
		c := change{s: [2]gitSide{{h[2], f[1]}, {h[3], f[1]}}}
		f = f[2:]
		if h[4][0] == 'R' || h[4][0] == 'C' {
			c.s[1].path, f = f[0], f[1:]
		}
		for i := range c.s {
			if strings.Trim(h[i+2], "0") == "" {
				c.s[i].id = ""
				if strings.Trim(strings.TrimPrefix(h[i], ":"), "0") == "" {
					c.s[i].path = ""
				}
			}
		}
		if h[4] != "U" && isDoc(c.s[0].path+c.s[1].path) {
			changes = append(changes, c)
		}
	}
	if len(revs) == 1 && !strings.Contains(revs[0], "..") {
		untracked, err := git(nil, append([]string{"ls-files", "-z", "--others", "--exclude-standard", "--full-name", "--"}, paths...)...)
		if err != nil {
			return err
		}
		for _, p := range fields(untracked) {
			if isDoc(p) {
				changes = append(changes, change{s: [2]gitSide{{}, {path: p}}})
			}
		}
	}

	var ids []byte
	for _, c := range changes {
		for _, s := range c.s {
			if s.id != "" {
				ids = append(ids, s.id+"\n"...)
			}
		}
	}
	blobs, err := git(ids, "cat-file", "--batch")
	if err != nil {
		return err
	}
	r := bufio.NewReader(bytes.NewReader(blobs))
	for i := range changes {
		for k, s := range changes[i].s {
			switch {
			case s.id != "":
				line, _ := r.ReadString('\n')
				h := strings.Fields(line)
				if len(h) != 3 {
					return fmt.Errorf("git cat-file: %s", strings.TrimSpace(line))
				}
				n, _ := strconv.Atoi(h[2])
				buf := make([]byte, n+1)
				if _, err := io.ReadFull(r, buf); err != nil {
					return err
				}
				changes[i].data[k] = buf[:n]
			case s.path != "":
				if changes[i].data[k], err = os.ReadFile(filepath.Join(root, s.path)); err != nil {
					return err
				}
			}
		}
	}

	var ds []*model.Delta
	for _, c := range changes {
		if !api.IsModel(c.data[0]) && !api.IsModel(c.data[1]) {
			continue
		}
		name := cmp.Or(c.s[1].path, c.s[0].path)
		d, _, err := api.Diff(api.DiffInput{Data: c.data[0], Name: name}, api.DiffInput{Data: c.data[1], Name: name})
		if err != nil {
			fmt.Println(err)
			out, err := diff([]string{"--no-textconv"}, ":(top)"+name)
			if err != nil {
				return err
			}
			os.Stdout.Write(out)
			continue
		}
		d.Name = stem(name)
		ds = append(ds, d)
	}
	fmt.Print(model.Summary(ds, all))
	return nil
}
