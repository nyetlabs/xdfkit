package model

import (
	"reflect"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/canon"
)

func diffText(t *testing.T, a, b *Model) string {
	t.Helper()
	d, err := Diff(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return d.Text(false)
}

func pack(objs ...*Object) *Model { return &Model{Schema: SchemaID, Objects: objs} }

func grid(key string, rows, cols int, x, y Addr) *Object {
	o := obj(key, 0x100, 0.5)
	o.Shape, o.Rows, o.Cols = "2d", rows, cols
	axis := func(a Addr) *Axis {
		return &Axis{Source: "image", Address: AddrOf(a), Data: &Data{Bits: 16, Endian: "little"}, Value: Value{Conversion: Conversion{Factor: 1}}}
	}
	o.X, o.Y = axis(x), axis(y)
	return o
}

func TestDiff(t *testing.T) {
	named := func(key string, addr Addr, comment string) *Object {
		o := obj(key, addr, 1)
		o.Comment = comment
		return o
	}
	filed := func(id int) *Model {
		o := obj("A", 0x10, 1)
		o.Categories = []int{id}
		o.Alternates = []Alternate{{Categories: []int{id}, Value: o.Value}}
		m := pack(o)
		m.Categories = []*Category{{id, "Boost"}}
		return m
	}
	near := obj("A", 0x10, 0.30000001)
	near.Data = Data{Bits: 16, Endian: "big", Signed: true}
	near.Value.Conversion.Offset = -48
	near.Value.Min = new(float64)
	moved := grid("G", 2, 4, 0x20, 0x30)
	moved.Y.Source = "ordinal"
	for _, c := range []struct {
		a, b *Model
		want string
	}{
		{pack(obj("A", 0x10, 1), obj("B", 0x20, 1)), pack(obj("A", 0x30, 1), obj("C", 0x40, 2)),
			"-1 ~1 +1\n- B  0x20  scalar u8 *1 rpm\n~ A  address: 0x10 -> 0x30\n+ C  0x40  scalar u8 *2 rpm\n"},
		{pack(obj("A", 0x10, 1)), pack(obj("B", 0x10, 1)), "~1\n~ A -> B  0x10\n"},
		{pack(named("A", 0x10, "x"), named("A", 0x20, "y")), pack(named("A", 0x20, "y"), named("A", 0x10, "z")),
			"~1\n~ A  0x10  comment: \"x\" -> \"z\"\n"},
		{pack(obj("A", 0x10, 1), obj("B", 0x20, 1)), pack(obj("B", 0x20, 1), obj("A", 0x10, 1)), "maps reordered only\n"},
		{filed(1), filed(7), "no changes\n"},
		{pack(obj("A", 0x10, 0.3)), pack(obj("A", 0x10, 0.30000001)), "~1\n~ A  0x10  scale: *0.3 rpm -> *0.30000001 rpm\n"},
		{pack(obj("A", 0x10, 1)), pack(near), "~1\n~ A  0x10\n    data: u8 -> s16be\n    scale: *1 rpm -> *0.3 -48 rpm\n    range: (none) -> 0..\n"},
		{pack(grid("G", 2, 4, 0x20, 0x30)), pack(grid("G", 4, 2, 0x30, 0x20)), "~1\n~ G  0x100  axes swapped: x now 0x30, y now 0x20 (size 2x4 -> 4x2)\n"},
		{pack(grid("G", 2, 4, 0x20, 0x30)), pack(moved), "~1\n~ G  0x100  y: 0x30 u16le *1 -> ordinal 0x30 u16le *1\n"},
		{pack(obj("A", 1, 1), obj("B", 2, 1), obj("C", 3, 1)), pack(obj("A", 1, 2), obj("B", 2, 2), obj("C", 3, 2)),
			"~3\n~ 3 maps  scale: *1 rpm -> *2 rpm\n    maps: A, B, C\n"},
		{nil, &Model{Provenance: &Provenance{Origin: "detected"}, Objects: []*Object{obj("A", 1, 1), obj("B", 2, 1)}}, "new definition, 2 maps (detected)\n"},
	} {
		if got := diffText(t, c.a, c.b); got != c.want {
			t.Errorf("got\n%s\nwant\n%s", got, c.want)
		}
	}
}

func TestDiffDefaults(t *testing.T) {
	var ms [2]Model
	for i, conv := range []string{``, `, "conversion": {"factor": 1, "offset": 0}`} {
		doc := `{"schema": "xdfkit-model/1", "objects": [{"id": "A", "shape": "value", "address": "0x10", "rows": 1, "cols": 1, "data": {"bits": 8}, "value": {"precision": 0` + conv + `}}]}`
		if err := canon.Unmarshal([]byte(doc), &ms[i]); err != nil {
			t.Fatal(err)
		}
	}
	if got := diffText(t, &ms[0], &ms[1]); got != "no changes\n" {
		t.Error(got)
	}
}

// A new field in a compacted group must be shown by its renderer.
func TestDiffGroups(t *testing.T) {
	if reflect.TypeFor[Data]().NumField() != 4 || reflect.TypeFor[Conversion]().NumField() != 3 {
		t.Error("update the compact groups in diff.go")
	}
}

func TestSummary(t *testing.T) {
	var ds []*Delta
	for i, name := range []string{"one", "two"} {
		d, err := Diff(pack(obj("A", 0x10, 1), obj("B", 0x20, 1)), pack(obj("A", 0x10, 2), obj("B", Addr(0x30+i), 1)))
		if err != nil {
			t.Fatal(err)
		}
		d.Name = name
		ds = append(ds, d)
	}
	want := "2 files  ~4\n\nshared changes\n~ A  scale: *1 rpm -> *2 rpm\n    in 2 files: one, two\n\n" +
		"one  ~2\n~ B  address: 0x20 -> 0x30\n\ntwo  ~2\n~ B  address: 0x20 -> 0x31\n"
	if got := Summary(ds, false); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := Summary(ds, true); strings.Count(got, "~ A  0x10") != 2 {
		t.Error(got)
	}
}
