package xdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"go.nyet.org/xdfkit/model"
)

const testModule = "{b10c0e00-1234-5678-9abc-def012345678}"

func cell(id string, addr model.Addr) *model.Object {
	return &model.Object{
		Key: id, ID: id, Shape: "value", Address: addr, Rows: 1, Cols: 1,
		Data:  model.Data{Bits: 8},
		Value: model.Value{Conversion: model.Conversion{Factor: 1}},
	}
}

func TestChecksumAbsent(t *testing.T) {
	b := mustWrite(t, &model.Model{Schema: model.SchemaID, Objects: []*model.Object{cell("C", 0x10)}}, nil)
	if bytes.Contains(b, []byte("XDFCHECKSUM")) {
		t.Fatalf("nil checksum wrote an element:\n%s", b)
	}
}

func TestChecksumWrite(t *testing.T) {
	m := &model.Model{
		Schema:   model.SchemaID,
		Objects:  []*model.Object{cell("C", 0x10)},
		Checksum: &model.Checksum{Module: strings.ToUpper(testModule), Slot: "SLOT", Index: 0},
	}
	b := mustWrite(t, m, nil)
	const want = `  <XDFCHECKSUM uniqueid="0x2">
    <title>SLOT</title>
    <REGION>
      <pluginmoduleid>b10c0e00-1234-5678-9abc-def012345678</pluginmoduleid>
      <datastart>0x0</datastart>
      <dataend>0x0</dataend>
      <storeaddress>0x0</storeaddress>
      <calculationmethod>0x0</calculationmethod>
    </REGION>
  </XDFCHECKSUM>`
	if !bytes.Contains(b, []byte(want)) {
		t.Fatalf("checksum:\n%s", b)
	}
	if bytes.Index(b, []byte("XDFCONSTANT")) > bytes.Index(b, []byte("XDFCHECKSUM")) {
		t.Fatal("checksum precedes the tables")
	}
	m.Checksum.Slot = "OTHER"
	m.Checksum.Index = 9
	b, err := Write(m, nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("<title>OTHER</title>")) || !bytes.Contains(b, []byte("<calculationmethod>0x9</calculationmethod>")) {
		t.Fatalf("index 9:\n%s", b)
	}
	m.Checksum.Index = -1
	if _, err := Write(m, nil, "t"); err == nil {
		t.Fatal("negative index wrote")
	}
	m.Checksum.Index = 0
	m.Checksum.Module = "not-a-guid"
	if _, err := Write(m, nil, "t"); err == nil {
		t.Fatal("bad module wrote")
	}
}

func TestChecksumNextID(t *testing.T) {
	addr := model.Addr(0x941C)
	ax := &model.Axis{
		Source: "image", Stored: "subtract", Address: &addr,
		Data:  &model.Data{Bits: 8},
		Value: model.Value{Conversion: model.Conversion{Factor: 0.75, Offset: -48}},
	}
	obj := func(id string, a model.Addr) *model.Object {
		x := *ax
		return &model.Object{
			Key: id, ID: id, Shape: "1d", Address: a, Rows: 1, Cols: 4,
			Data:  model.Data{Bits: 8},
			Value: model.Value{Conversion: model.Conversion{Factor: 1}},
			X:     &x,
		}
	}
	m := &model.Model{
		Schema:   model.SchemaID,
		Objects:  []*model.Object{obj("A", 0x9420), obj("B", 0x9430)},
		Checksum: &model.Checksum{Module: testModule, Slot: "SLOT", Index: 2},
	}
	b := mustWrite(t, m, nil)
	if !bytes.Contains(b, []byte(`linkobjid="0x3"`)) || !bytes.Contains(b, []byte(`<XDFCHECKSUM uniqueid="0x4">`)) {
		t.Fatalf("uniqueid:\n%s", b)
	}
	if !bytes.Contains(b, []byte("<calculationmethod>0x2</calculationmethod>")) {
		t.Fatalf("index:\n%s", b)
	}
}

func TestChecksumRead(t *testing.T) {
	bare := strings.Trim(testModule, "{}")
	one := func(uid, module, method, title string) string {
		return fmt.Sprintf(`<XDFCHECKSUM uniqueid="%s"><title>%s</title><REGION><pluginmoduleid>%s</pluginmoduleid><calculationmethod>%s</calculationmethod></REGION></XDFCHECKSUM>`, uid, title, module, method)
	}
	read := func(t *testing.T, parts ...string) (*model.Model, []string) {
		t.Helper()
		x := `<?xml version="1.0"?><XDFFORMAT version="1.80"><XDFHEADER><DEFAULTS datasizeinbits="8" sigdigits="2" outputtype="1" signed="0" lsbfirst="1" float="0"/></XDFHEADER><XDFCONSTANT uniqueid="0x1"><title>C</title><EMBEDDEDDATA mmedaddress="0x10" mmedelementsizebits="8"/><MATH equation="X"><VAR id="X"/></MATH></XDFCONSTANT>` + strings.Join(parts, "") + `</XDFFORMAT>`
		m, ws, err := Read([]byte(x), nil)
		if err != nil {
			t.Fatal(err)
		}
		return m, ws
	}
	m, ws := read(t, one("0x2", " "+strings.ToUpper(testModule)+" ", "0x0", "SLOT"))
	if m.Checksum == nil || m.Checksum.Module != testModule || m.Checksum.Slot != "SLOT" || m.Checksum.Index != 0 || len(ws) != 0 {
		t.Fatalf("braced: %+v %q", m.Checksum, ws)
	}
	m, ws = read(t, one("0x2", bare, "0x9", "OTHER"))
	if m.Checksum == nil || m.Checksum.Slot != "OTHER" || m.Checksum.Index != 9 || len(ws) != 0 {
		t.Fatalf("index: %+v %q", m.Checksum, ws)
	}
	m, ws = read(t, one("0x2", "not-a-guid", "0x0", "X"))
	if m.Checksum != nil || len(ws) != 1 || !strings.Contains(ws[0], "not a GUID") {
		t.Fatalf("bad module: %+v %q", m.Checksum, ws)
	}
	m, ws = read(t, one("0x2", bare, "nope", "X"))
	if m.Checksum != nil || len(ws) != 1 || !strings.Contains(ws[0], "not hex") {
		t.Fatalf("bad method: %+v %q", m.Checksum, ws)
	}
	m, ws = read(t, one("0x2", bare, "0x1", "FIRST"), one("0x3", bare, "0x2", "SECOND"))
	if m.Checksum == nil || m.Checksum.Slot != "FIRST" || m.Checksum.Index != 1 || len(ws) != 1 || !strings.Contains(ws[0], "0x3") || !strings.Contains(ws[0], "ignored") {
		t.Fatalf("further: %+v %q", m.Checksum, ws)
	}
	m, ws = read(t, one("0x2", "not-a-guid", "0x0", "X"), one("0x3", bare, "0x2", "SECOND"))
	if m.Checksum == nil || m.Checksum.Slot != "SECOND" || m.Checksum.Index != 2 || len(ws) != 1 || !strings.Contains(ws[0], "not a GUID") {
		t.Fatalf("second maps: %+v %q", m.Checksum, ws)
	}
}

func TestChecksumMeta(t *testing.T) {
	m := &model.Model{
		Schema:   model.SchemaID,
		Objects:  []*model.Object{cell("C", 0x10)},
		Checksum: &model.Checksum{Module: strings.ToUpper(testModule), Slot: "SLOT", Index: 3},
	}
	x, err := Write(m, nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	meta, err := Meta(m, x, "xdfkit test")
	if err != nil {
		t.Fatal(err)
	}
	got, ws, err := Read(x, meta)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 0 {
		t.Fatalf("warnings %q", ws)
	}
	if g, w := marshal(t, got), marshal(t, m); !bytes.Equal(g, w) {
		t.Fatalf("metadata: %s", firstDiff(g, w))
	}
	v, ws, err := Read(x, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 0 || v.Checksum == nil || v.Checksum.Module != testModule || v.Checksum.Slot != "SLOT" || v.Checksum.Index != 3 {
		t.Fatalf("view: %+v %q", v.Checksum, ws)
	}
}
