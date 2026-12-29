package model

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.nyet.org/xdfkit/canon"
)

const none = "(none)"

// Delta is what changed between two definitions (docs/design.md, diff).
type Delta struct {
	Name  string   // shown in the header
	whole string   // set when one side is absent
	note  string   // set when nothing visible changed
	top   []string // file-level changes
	objs  []objDelta
}

type objDelta struct {
	mark, name, addr string
	renamed          bool
	brief            string   // added or removed map
	lines            []string // changed fields
}

type node = map[string]any

// compact is a group of fields shown as one value. raw keeps the fields,
// so a change the text hides is still reported.
type compact struct {
	short, full, raw string
}

type side struct {
	o    *Object
	t    node
	i    int
	used bool
}

// Diff compares two definitions. A nil side is an absent file.
func Diff(before, after *Model) (*Delta, error) {
	d := &Delta{}
	a, errA := sides(before)
	b, errB := sides(after)
	if err := errors.Join(errA, errB); err != nil {
		return nil, err
	}
	if before == nil || after == nil {
		m, what := after, "new"
		if m == nil {
			m, what = before, "deleted"
		}
		d.whole = fmt.Sprintf("%s definition, %d maps", what, len(m.Objects))
		if m.Provenance != nil && m.Provenance.Origin != "" {
			d.whole += " (" + m.Provenance.Origin + ")"
		}
	} else {
		ta, errA := topTree(before)
		tb, errB := topTree(after)
		if err := errors.Join(errA, errB); err != nil {
			return nil, err
		}
		d.top = walk("", ta, tb)
	}

	pair := make([]*side, len(b))
	byName := map[string][]*side{}
	for _, s := range a {
		byName[nameOf(s.o)] = append(byName[nameOf(s.o)], s)
	}
	for _, same := range []func(x, y *side) bool{
		func(x, y *side) bool { return reflect.DeepEqual(x.t, y.t) },
		func(x, y *side) bool { return x.o.Address == y.o.Address },
		func(x, y *side) bool { return true },
	} {
		for j, y := range b {
			if pair[j] != nil {
				continue
			}
			xs := byName[nameOf(y.o)]
			if i := slices.IndexFunc(xs, func(x *side) bool { return !x.used && same(x, y) }); i >= 0 {
				xs[i].used, pair[j] = true, xs[i]
			}
		}
	}
	last, reordered := -1, false
	for _, x := range pair {
		if x != nil {
			reordered, last = reordered || x.i < last, max(last, x.i)
		}
	}

	gone, came := map[cellSpan][]*side{}, map[cellSpan][]int{}
	for _, x := range a {
		if !x.used {
			gone[spanOf(x.o)] = append(gone[spanOf(x.o)], x)
		}
	}
	for j, y := range b {
		if pair[j] == nil {
			came[spanOf(y.o)] = append(came[spanOf(y.o)], j)
		}
	}
	for s, xs := range gone {
		if js := came[s]; len(xs) == 1 && len(js) == 1 {
			xs[0].used, pair[js[0]] = true, xs[0]
		}
	}

	for _, x := range a {
		if !x.used {
			d.objs = append(d.objs, objDelta{mark: "-", name: label(x.o), addr: show(x.t["address"]), brief: brief(x.t, "size", "data", "scale")})
		}
	}
	var added []objDelta
	for j, y := range b {
		x := pair[j]
		e := objDelta{mark: "~", name: label(y.o), addr: show(y.t["address"])}
		switch {
		case x == nil:
			e.mark, e.brief = "+", brief(y.t, "size", "data", "scale")
			added = append(added, e)
			continue
		case reflect.DeepEqual(x.t, y.t):
			continue
		}
		if nameOf(x.o) != nameOf(y.o) {
			e.name, e.renamed = label(x.o)+" -> "+e.name, true
			for _, s := range []*side{x, y} {
				if k := s.t["key"]; k == nil || k == s.t["id"] {
					delete(s.t, "key")
					delete(s.t, "id")
				}
			}
		}
		if x.o.Address != y.o.Address {
			e.addr = ""
		}
		e.lines = swapAxes(x, y)
		e.lines = append(e.lines, walk("", x.t, y.t)...)
		d.objs = append(d.objs, e)
	}
	d.objs = append(d.objs, added...)
	if d.whole == "" && len(d.top)+len(d.objs) == 0 {
		d.note = "no changes"
		if reordered {
			d.note = "maps reordered only"
		}
	}
	return d, nil
}

// swapAxes undoes the axis fields that traded places between x and y and
// describes them in one line.
func swapAxes(a, b *side) []string {
	ax, _ := a.t["x"].(node)
	ay, _ := a.t["y"].(node)
	bx, _ := b.t["x"].(node)
	by, _ := b.t["y"].(node)
	if ax == nil || ay == nil || bx == nil || by == nil {
		return nil
	}
	eq := reflect.DeepEqual
	var keys []string
	for _, k := range fieldOrder(ax, ay) {
		if !eq(ax[k], ay[k]) && eq(ax[k], by[k]) && eq(ay[k], bx[k]) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	lead := keys[0]
	if slices.Contains(keys, "scale") {
		lead = "scale"
	}
	what := "axes"
	if !eq(ax, by) || !eq(ay, bx) {
		what = "x/y " + strings.Join(keys, ", ")
	}
	line := fmt.Sprintf("%s swapped: x now %s, y now %s", what, show(bx[lead]), show(by[lead]))
	if a.o.Rows == b.o.Cols && a.o.Cols == b.o.Rows && a.o.Shape == b.o.Shape && a.o.Rows != a.o.Cols {
		line += " (size " + show(a.t["size"]) + " -> " + show(b.t["size"]) + ")"
		delete(a.t, "size")
		delete(b.t, "size")
	}
	for _, k := range keys {
		for _, t := range []node{ax, ay, bx, by} {
			delete(t, k)
		}
	}
	return []string{line}
}

// Reformatted marks a delta without changes whose bytes still differ.
func (d *Delta) Reformatted() {
	if d.note == "no changes" {
		d.note = "no model changes (stamp, formatting, or category numbering only)"
	}
}

func label(o *Object) string { return cmp.Or(nameOf(o), "(unnamed)") }

func tree(v any) (node, error) {
	t, err := canon.Tree(v)
	n, _ := t.(node)
	return n, err
}

func setNames(t node, names []string) {
	delete(t, "categories")
	if len(names) > 0 {
		l := make([]any, len(names))
		for i, n := range names {
			l[i] = n
		}
		t["categories"] = l
	}
}

func topTree(m *Model) (node, error) {
	c := *m
	c.Objects, c.Categories = nil, nil
	t, err := tree(&c)
	if err != nil {
		return nil, err
	}
	delete(t, "objects")
	var ids []int
	for _, cat := range m.Categories {
		if cat != nil {
			ids = append(ids, cat.ID)
		}
	}
	setNames(t, catNames(m, ids))
	return t, nil
}

func sides(m *Model) ([]*side, error) {
	if m == nil {
		return nil, nil
	}
	out := make([]*side, 0, len(m.Objects))
	for _, o := range m.Objects {
		if o == nil {
			continue
		}
		t, err := tree(o)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label(o), err)
		}
		setNames(t, catNames(m, o.Categories))
		size := fmt.Sprintf("%dx%d", o.Rows, o.Cols)
		switch {
		case o.Shape == "value" && o.Rows == 1 && o.Cols == 1:
			size = "scalar"
		case o.Shape == "1d" && o.Rows == 1:
			size = strconv.Itoa(o.Cols)
		case o.Shape != "2d":
			size = o.Shape + " " + size
		}
		group(t, t, "size", []string{"shape", "rows", "cols"}, func(node, func(any) string) string { return size })
		squeeze(t)
		for _, k := range []string{"x", "y"} {
			if ax, ok := t[k].(node); ok {
				squeeze(ax)
			}
		}
		alts, _ := t["alternates"].([]any)
		for i, alt := range alts {
			setNames(alt.(node), catNames(m, o.Alternates[i].Categories))
			squeeze(alt.(node))
			for _, k := range []string{"x", "y"} {
				if v, ok := alt.(node)[k].(node); ok {
					squeezeValue(v, v)
				}
			}
		}
		out = append(out, &side{o: o, t: t, i: len(out)})
	}
	return out, nil
}

// group moves keys of src into one compact value dst[name].
func group(src, dst node, name string, keys []string, text func(node, func(any) string) string) {
	g := node{}
	for _, k := range keys {
		if v, ok := src[k]; ok {
			g[k] = v
			delete(src, k)
		}
	}
	raw, _ := json.Marshal(g)
	dst[name] = compact{text(g, shortNum), text(g, fullNum), string(raw)}
}

func squeeze(t node) {
	if v, ok := t["view"].(node); ok && v["radix"] == json.Number("10") {
		delete(v, "radix")
		if len(v) == 0 {
			delete(t, "view")
		}
	}
	if d, ok := t["data"].(node); ok {
		group(d, t, "data", []string{"bits", "endian", "signed", "float"}, func(g node, _ func(any) string) string {
			kind := "u"
			switch {
			case g["float"] == true:
				kind = "f"
			case g["signed"] == true:
				kind = "s"
			}
			end := map[any]string{nil: "", "little": "le", "big": "be"}[g["endian"]]
			return kind + show(g["bits"]) + end
		})
	}
	if v, ok := t["value"].(node); ok {
		delete(t, "value")
		squeezeValue(v, t)
	}
}

func squeezeValue(v, dst node) {
	group(v, dst, "scale", []string{"units", "conversion"}, func(g node, num func(any) string) string {
		c, _ := g["conversion"].(node)
		s := "*" + num(cmp.Or[any](c["factor"], json.Number("1")))
		if c["reciprocal"] == true {
			s = s[1:] + "/x"
		}
		if off := c["offset"]; off != nil {
			s += " " + strings.Replace("+"+num(off), "+-", "-", 1)
		}
		if u, _ := g["units"].(string); u != "" {
			s += " " + u
		}
		return s
	})
	if v["min"] != nil || v["max"] != nil {
		group(v, dst, "range", []string{"min", "max"}, func(g node, num func(any) string) string {
			return num(g["min"]) + ".." + num(g["max"])
		})
	}
	for k, x := range v {
		delete(v, k)
		if _, taken := dst[k]; k == "description" || taken && k != "scale" && k != "range" {
			k = "value." + k
		}
		dst[k] = x
	}
}

func shortNum(v any) string {
	n, ok := v.(json.Number)
	if !ok {
		return ""
	}
	f, _ := n.Float64()
	if a := math.Abs(f); a >= 1e5 && a < 1e15 {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'g', 6, 64)
}

func fullNum(v any) string {
	n, ok := v.(json.Number)
	if !ok {
		return ""
	}
	f, _ := n.Float64()
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func brief(t node, keys ...string) string {
	var parts []string
	for _, k := range keys {
		if v, ok := t[k]; ok {
			parts = append(parts, show(v))
		}
	}
	return strings.Join(parts, " ")
}

func show(v any) string {
	switch v := v.(type) {
	case nil:
		return none
	case compact:
		return v.short
	case json.Number:
		return strings.TrimSuffix(string(v), ".0")
	case string:
		if v == "" || strings.ContainsAny(v, " \t\n\",") {
			return strconv.Quote(v)
		}
		return v
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = show(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case node:
		var parts []string
		for _, k := range fieldOrder(v, nil) {
			parts = append(parts, k+"="+show(v[k]))
		}
		return "{" + strings.Join(parts, " ") + "}"
	}
	return fmt.Sprint(v)
}

var leading = []string{"key", "id", "address", "cpu", "size", "source", "data", "scale", "range"}

func fieldOrder(a, b node) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	rank := func(k string) int {
		if i := slices.Index(leading, k); i >= 0 {
			return i
		}
		if k == "x" || k == "y" {
			return len(leading) + 1
		}
		return len(leading)
	}
	slices.SortFunc(keys, func(x, y string) int { return cmp.Or(rank(x)-rank(y), strings.Compare(x, y)) })
	return keys
}

func walk(prefix string, a, b node) []string {
	var out []string
	for _, k := range fieldOrder(a, b) {
		x, y := a[k], b[k]
		if reflect.DeepEqual(x, y) {
			continue
		}
		path := prefix + k
		xm, xok := x.(node)
		ym, yok := y.(node)
		xl, xlist := x.([]any)
		yl, ylist := y.([]any)
		switch {
		case (xok || yok) && prefix == "" && (k == "x" || k == "y") && xm["source"] != ym["source"]:
			x, y = axisText(xm), axisText(ym)
		case xok || yok:
			out = append(out, walk(path+".", xm, ym)...)
			continue
		case xlist && ylist && len(xl) == len(yl) && len(xl) > 0 && isNode(xl[0]) && isNode(yl[0]):
			for i := range xl {
				out = append(out, walk(fmt.Sprintf("%s[%d].", path, i), xl[i].(node), yl[i].(node))...)
			}
			continue
		case (xlist || ylist) && len(xl)+len(yl) > 4:
			if s := members(xl, yl); s != "" {
				out = append(out, path+": "+s)
				continue
			}
		}
		sx, sy := show(x), show(y)
		if strings.HasSuffix(k, "description") || k == "comment" {
			sx, sy = quoted(x), quoted(y)
		}
		if sx == sy {
			sx, sy = exact(x), exact(y)
			if sx == sy {
				sx, sy = x.(compact).raw, y.(compact).raw
			}
		}
		out = append(out, path+": "+sx+" -> "+sy)
	}
	return out
}

func quoted(v any) string {
	if s, ok := v.(string); ok {
		return strconv.Quote(s)
	}
	return show(v)
}

func isNode(v any) bool { _, ok := v.(node); return ok }

func exact(v any) string {
	if c, ok := v.(compact); ok {
		return c.full
	}
	return fmt.Sprint(v)
}

func axisText(t node) any {
	if t == nil {
		return nil
	}
	s := brief(t, "address", "data", "scale")
	if t["source"] != "image" {
		s = show(t["source"]) + " " + s
	}
	return compact{short: s, full: show(t)}
}

// members lists what left and joined a list of strings.
func members(a, b []any) string {
	var parts []string
	for i, l := range [][]any{a, b} {
		other := [][]any{b, a}[i]
		for _, v := range l {
			if _, ok := v.(string); !ok {
				return ""
			}
			if !slices.Contains(other, v) {
				parts = append(parts, "-+"[i:i+1]+show(v))
			}
		}
	}
	return strings.Join(parts, " ")
}

func counts(ds ...*Delta) string {
	n := map[string]int{}
	for _, d := range ds {
		if d.whole == "" {
			for _, e := range d.objs {
				n[e.mark]++
			}
		}
	}
	var parts []string
	for _, m := range []string{"-", "~", "+"} {
		if n[m] > 0 {
			parts = append(parts, m+strconv.Itoa(n[m]))
		}
	}
	return strings.Join(parts, " ")
}

func join(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

func few(names []string, limit int) string {
	if len(names) > limit {
		return strings.Join(names[:limit], ", ") + fmt.Sprintf(", +%d more", len(names)-limit)
	}
	return strings.Join(names, ", ")
}

func (d *Delta) header() string {
	return join("  ", d.Name, cmp.Or(d.whole, d.note, counts(d))) + "\n"
}

// Text renders the delta. all lists every map on its own.
func (d *Delta) Text(all bool) string {
	return d.header() + d.body(d.entries(all), all)
}

// entries are the file-level changes, which have no mark, then the maps.
func (d *Delta) entries(all bool) []objDelta {
	if d.whole != "" && !all {
		return nil
	}
	var out []objDelta
	for _, l := range d.top {
		out = append(out, objDelta{lines: []string{l}})
	}
	return append(out, d.objs...)
}

func (e objDelta) key() string { return e.mark + e.brief + "\n" + strings.Join(e.lines, "\n") }

// poolable changes may be merged across different maps.
func (e objDelta) poolable() bool { return e.mark == "~" && !e.renamed }

// text renders the change under head, on one line when it has one field.
func (e objDelta) text(head string) string {
	if e.mark == "" {
		return "  " + e.lines[0] + "\n"
	}
	head = join("  ", e.mark+" "+head, e.brief)
	if len(e.lines) == 1 {
		return head + "  " + e.lines[0] + "\n"
	}
	for _, l := range e.lines {
		head += "\n    " + l
	}
	return head + "\n"
}

type pool struct {
	e            objDelta
	names, files []string
}

func (p *pool) text() string {
	s := p.e.text(p.e.name)
	if len(p.names) > 1 {
		s = p.e.text(fmt.Sprintf("%d maps", len(p.names))) + "    maps: " + few(p.names, 8) + "\n"
	}
	if len(p.files) > 1 {
		s += fmt.Sprintf("    in %d files: %s\n", len(p.files), few(p.files, 3))
	}
	return s
}

// gather pools entries by key, in order of first appearance.
func gather(pools map[string]*pool, order *[]*pool, key, file string, e objDelta) {
	p := pools[key]
	if p == nil {
		p = &pool{e: e}
		pools[key] = p
		*order = append(*order, p)
	}
	if !slices.Contains(p.names, e.name) {
		p.names = append(p.names, e.name)
	}
	if !slices.Contains(p.files, file) {
		p.files = append(p.files, file)
	}
}

func (d *Delta) body(es []objDelta, all bool) string {
	pools := map[string]*pool{}
	var order []*pool
	if !all {
		for _, e := range es {
			if e.poolable() {
				gather(pools, &order, e.key(), d.Name, e)
			}
		}
	}
	var b strings.Builder
	for _, e := range es {
		if p := pools[e.key()]; p == nil || len(p.names) < 3 || !e.poolable() {
			b.WriteString(e.text(join("  ", e.name, e.addr)))
		}
	}
	for _, p := range order {
		if len(p.names) >= 3 {
			b.WriteString(p.text())
		}
	}
	return b.String()
}

// Summary renders the deltas of several files. A change found in two or
// more files is listed once, ahead of the changes left in each file.
func Summary(ds []*Delta, all bool) string {
	var b strings.Builder
	if len(ds) > 1 {
		fmt.Fprintf(&b, "%s\n\n", join("  ", fmt.Sprintf("%d files", len(ds)), counts(ds...)))
	}
	wide, pools := map[string]*pool{}, map[string]*pool{}
	var order []*pool
	key := func(e objDelta) string {
		if p := wide[e.key()]; p != nil && e.poolable() && len(p.names) >= 3 && len(p.files) >= 2 {
			return e.key()
		}
		return e.name + "\x00" + e.key()
	}
	if !all {
		for _, d := range ds {
			for _, e := range d.entries(false) {
				if e.poolable() {
					gather(wide, &order, e.key(), d.Name, e)
				}
			}
		}
		order = nil
		for _, d := range ds {
			for _, e := range d.entries(false) {
				gather(pools, &order, key(e), d.Name, e)
			}
		}
	}
	shared := func(e objDelta) bool { p := pools[key(e)]; return p != nil && len(p.files) >= 2 }
	slices.SortStableFunc(order, func(x, y *pool) int {
		return cmp.Or(strings.Index(" -~+", x.e.mark)-strings.Index(" -~+", y.e.mark), len(y.files)-len(x.files))
	})
	if order = slices.DeleteFunc(order, func(p *pool) bool { return len(p.files) < 2 }); len(order) > 0 {
		b.WriteString("shared changes\n")
		for _, p := range order {
			b.WriteString(p.text())
		}
		b.WriteString("\n")
	}
	for _, d := range ds {
		es := d.entries(all)
		n := len(es)
		if rest := slices.DeleteFunc(es, shared); len(rest) > 0 || n == 0 {
			b.WriteString(d.header() + d.body(rest, all) + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}
