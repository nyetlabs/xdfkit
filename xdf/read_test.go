package xdf

import (
	"strings"
	"testing"

	"go.nyet.org/xdfkit/model"
)

func readXDF(t *testing.T, header, xLabels, xAddr string) (*model.Model, []string) {
	t.Helper()
	x := `<XDFAXIS id="x">
      <indexcount>2</indexcount>
      ` + xLabels + `
      <MATH equation="X"><VAR id="X" /></MATH>
    </XDFAXIS>`
	if xAddr != "" {
		x = `<XDFAXIS id="x">
      <EMBEDDEDDATA mmedaddress="` + xAddr + `" mmedelementsizebits="16" />
      <indexcount>2</indexcount>
      <MATH equation="X"><VAR id="X" /></MATH>
    </XDFAXIS>`
	}
	src := `<?xml version="1.0"?>
<XDFFORMAT version="1.80">
  <XDFHEADER>
    <deftitle>t</deftitle>
    ` + header + `
    <DEFAULTS datasizeinbits="8" sigdigits="2" outputtype="1" signed="0" lsbfirst="1" float="0" />
  </XDFHEADER>
  <XDFTABLE uniqueid="0x1">
    <title>M</title>
    ` + x + `
    <XDFAXIS id="y"><indexcount>1</indexcount><MATH equation="X"><VAR id="X" /></MATH></XDFAXIS>
    <XDFAXIS id="z">
      <EMBEDDEDDATA mmedaddress="0x8DD0" mmedelementsizebits="8" mmedrowcount="1" mmedcolcount="2" />
      <MATH equation="X"><VAR id="X" /></MATH>
    </XDFAXIS>
  </XDFTABLE>
</XDFFORMAT>`
	m, ws, err := Read([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	return m, ws
}

func TestReadBaseOffset(t *testing.T) {
	labels := `<LABEL index="0" value="10" /><LABEL index="1" value="20" />`
	for _, c := range []struct {
		name, header string
		addr         model.Addr
		axis         model.Addr
	}{
		{"elem", `<baseoffset>-32768</baseoffset>`, 0x0DD0, 0x0DC0},
		{"attr-dec", `<BASEOFFSET offset="32768" subtract="1"/>`, 0x0DD0, 0x0DC0},
		{"attr-hex", `<BASEOFFSET offset="0x8000" subtract="1"/>`, 0x0DD0, 0x0DC0},
		{"number", `<BASEOFFSET number="32768" />`, 0x10DD0, 0x10DC0},
		{"tunerpro-zero", `<BASEOFFSET offset="0" subtract="0" />`, 0x8DD0, 0x8DC0},
		{"xdfkit-zero", `<baseoffset>0</baseoffset>`, 0x8DD0, 0x8DC0},
	} {
		m, ws := readXDF(t, c.header, labels, "0x8DC0")
		if len(ws) != 0 {
			t.Errorf("%s: warnings %q", c.name, ws)
		}
		o := m.Objects[0]
		if o.Address != c.addr {
			t.Errorf("%s: cell %#x, want %#x", c.name, o.Address, c.addr)
		}
		if o.X == nil || o.X.Address == nil || *o.X.Address != c.axis {
			t.Errorf("%s: axis %+v, want %#x", c.name, o.X, c.axis)
		}
	}
	m, ws := readXDF(t, `<baseoffset>nope</baseoffset>`, labels, "0x8DC0")
	if m.Objects[0].Address != 0x8DD0 || len(ws) != 1 || !strings.Contains(ws[0], "baseoffset") {
		t.Errorf("bad offset: addr=%#x warnings=%q", m.Objects[0].Address, ws)
	}
}

func TestReadLabelAxes(t *testing.T) {
	header := `<baseoffset>0</baseoffset>`
	m, ws := readXDF(t, header, `<LABEL index="0" value="10" /><LABEL index="1" value="20" />`, "")
	if len(ws) != 0 {
		t.Errorf("numeric: warnings %q", ws)
	}
	x := m.Objects[0].X
	if x == nil || x.Source != "editable" || x.Data == nil || x.Data.Bits != 16 || len(x.Values) != 2 || x.Values[0] != 10 || x.Values[1] != 20 {
		t.Fatalf("numeric: %+v", x)
	}

	m, _ = readXDF(t, header, `<LABEL index="1" value="20" /><LABEL index="0" value="10" />`, "")
	if x = m.Objects[0].X; x == nil || len(x.Values) != 2 || x.Values[0] != 10 || x.Values[1] != 20 {
		t.Fatalf("shuffled: %+v", x)
	}

	for _, labels := range []string{
		`<LABEL index="0" value="1" /><LABEL index="1" value="2" />`,
		`<LABEL index="0" value="0" /><LABEL index="1" value="1" />`,
		`<LABEL index="0" value="low" /><LABEL index="1" value="high" />`,
	} {
		m, _ = readXDF(t, header, labels, "")
		if x = m.Objects[0].X; x == nil || x.Source != "ordinal" || len(x.Values) != 0 {
			t.Errorf("ordinal %s: %+v", labels, x)
		}
	}

	m, _ = readXDF(t, header, `<LABEL index="0" value="-55.0" /><LABEL index="1" value="-50.0" />`, "")
	x = m.Objects[0].X
	if x == nil || x.Source != "editable" || x.Data == nil || !x.Data.Signed || x.Value.Conversion.Factor != 0.1 {
		t.Fatalf("decimals: %+v", x)
	}

	m, _ = readXDF(t, header, `<LABEL index="0" value="-40000" /><LABEL index="1" value="0" />`, "")
	x = m.Objects[0].X
	if x == nil || x.Data == nil || !x.Data.Signed || x.Value.Conversion.Factor != 10 {
		t.Fatalf("signed scale: %+v", x)
	}
}
