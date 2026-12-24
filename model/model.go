// Package model is the canonical, format-neutral map definition model
// (docs/model.md). Readers convert into it and writers convert out of it; its
// JSON form, written through canon, is the interchange format, described by
// schema.json (generated from these types). It holds no format-specific
// residue: writers fill what the model lacks from defaults or a template file.
package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.nyet.org/xdfkit/canon"
)

// SchemaID names the schema version every model document carries.
const SchemaID = "xdfkit-model/1"

// Model is one map definition file.
type Model struct {
	Schema     string      `json:"schema" doc:"Schema version." enum:"xdfkit-model/1"`
	Provenance *Provenance `json:"provenance,omitempty" doc:"Where the definition was converted from."`
	Project    Project     `json:"project,omitzero" doc:"Project metadata."`
	Checksum   *Checksum   `json:"checksum,omitempty" doc:"TunerPro checksum plug-in, slot, and index. Optional. The caller supplies them. KP and CSV output ignore it."`
	Categories []*Category `json:"categories,omitempty" doc:"Categories (KP folders, XDF categories), referenced by id from objects."`
	Objects    []*Object   `json:"objects" doc:"Map definitions, in source order."`
}

// Provenance identifies the original file.
type Provenance struct {
	Format    string     `json:"format" doc:"Source format; image: located in a flash image by a program such as me7info." enum:"kp|xdf|a2l|damos|csv|image"`
	Origin    string     `json:"origin,omitempty" doc:"Where the definitions came from, whatever format carried them: damos or a2l (exported from Bosch data), handmade (made by hand, as KP map packs usually are), detected (found in the image by a program)." enum:"damos|a2l|handmade|detected"`
	File      string     `json:"file,omitempty" doc:"Original file name."`
	SHA256    string     `json:"sha256" doc:"SHA-256 of the original file (the image, for format image), lowercase hex." pattern:"^[0-9a-f]{64}$"`
	Subset    *Subset    `json:"subset,omitempty" doc:"Set when the definition is a subset of the original file's."`
	Verified  bool       `json:"verified,omitzero" doc:"A person checked every definition against the image."`
	Reference *Reference `json:"reference,omitempty" doc:"The definition a detected one was checked against."`
}

// Reference is the definition a detected one replaced, and how well they agree.
type Reference struct {
	Origin       string   `json:"origin" doc:"The reference's origin." enum:"damos|a2l|handmade"`
	File         string   `json:"file,omitempty" doc:"The reference's file name."`
	SHA256       string   `json:"sha256" doc:"SHA-256 of the reference file, lowercase hex." pattern:"^[0-9a-f]{64}$"`
	Agree        [2]int   `json:"agree" doc:"Names at the same address, and names in the reference."`
	Except       []string `json:"except,omitempty" doc:"Names the reference lists at another address, such as ESKONF."`
	Unreferenced []string `json:"unreferenced,omitempty" doc:"Located names the reference does not list."`
}

// Agreed is true when every reference name not in Except is at the same address.
func (r *Reference) Agreed() bool {
	return r != nil && r.Agree[1] > 0 && r.Agree[0]+len(r.Except) >= r.Agree[1]
}

// Subset says how a definition was cut down from the original's.
type Subset struct {
	Kind  string `json:"kind" doc:"tuner: the maps of a category table and their axes (Model.Tuner)." enum:"tuner"`
	Table string `json:"table" doc:"SHA-256 of the category table, lowercase hex." pattern:"^[0-9a-f]{64}$"`
}

// Origins are the values of Provenance.Origin.
var Origins = []string{"damos", "a2l", "handmade", "detected"}

// Project is file-level metadata.
type Project struct {
	Name    string `json:"name,omitempty" doc:"Project name."`
	Version string `json:"version,omitempty" doc:"Project version."`
}

// Checksum names the TunerPro plug-in that corrects the image, the slot that
// plug-in reports, and the index that plug-in is called with. Optional. The
// caller supplies the values. KP and CSV output ignore it.
type Checksum struct {
	Module string `json:"module" doc:"Plug-in id, a GUID in braces." pattern:"^\\{[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\\}$"`
	Slot   string `json:"slot" doc:"Slot id the plug-in reports."`
	Index  int    `json:"index" doc:"Index written as the XDF calculationmethod. The caller supplies it."`
}

// Category is a named group of objects.
type Category struct {
	ID   int    `json:"id" doc:"Identifier referenced by objects."`
	Name string `json:"name" doc:"Display name."`
}

// Object is one map definition: a single value, a curve or a map.
type Object struct {
	Key         string      `json:"key,omitempty" doc:"The source id. Empty when the id is blank. A repeated key is allowed."`
	ID          string      `json:"id" doc:"The source's own identifier (KP id, A2L name); not unique."`
	Description string      `json:"description,omitempty" doc:"Long description (KP name)."`
	Comment     string      `json:"comment,omitempty" doc:"Free-text comment."`
	Categories  []int       `json:"categories,omitempty" doc:"Category ids."`
	Shape       string      `json:"shape" doc:"value: one cell; 1d: a row of cols cells; 2d: rows by cols cells." enum:"value|1d|2d"`
	Inverse     bool        `json:"inverse,omitzero" doc:"KP \"2d Inverse\" organisation; its meaning is unconfirmed (docs/kp-format.md)."`
	VisLevel    int         `json:"vislevel,omitzero" doc:"TunerPro XDF vislevel (Show Up To / Show Only). 1 matches the WinOLS map-list marker (KP Marked); 0 is unmarked and written as XDF level 2."`
	Address     Addr        `json:"address" doc:"File offset of the first cell."`
	CPU         *Addr       `json:"cpu,omitempty" doc:"ECU/CPU address of the first cell when known (A2L/DAMOS before lowering; WinOLS StartAddr.Cpu). Omitted when unknown."`
	Rows        int         `json:"rows" doc:"Number of rows."`
	Cols        int         `json:"cols" doc:"Number of columns."`
	Data        Data        `json:"data" doc:"Cell storage."`
	Value       Value       `json:"value" doc:"Cell meaning and conversion."`
	Extremes    *Extremes   `json:"extremes,omitempty" doc:"Lowest and highest cells from a flash image scan (xdfkit -i). Not definition limits; omitted when not scanned. KP and XDF ignore this field."`
	View        View        `json:"view,omitzero" doc:"Display settings."`
	X           *Axis       `json:"x,omitempty" doc:"Column axis."`
	Y           *Axis       `json:"y,omitempty" doc:"Row axis."`
	Alternates  []Alternate `json:"alternates,omitempty" doc:"Other displays of the same cells. Address and storage stay on this object."`
	Nolint      []string    `json:"nolint,omitempty" doc:"Lint rules this object ignores, each RULE: reason. KP and XDF do not store this field."`
}

// Alternate is another display of an object's cells: a second unit or
// equation. X and Y, when set, replace that axis's display only.
type Alternate struct {
	ID          string `json:"id,omitempty" doc:"Source identifier of this display."`
	Description string `json:"description,omitempty" doc:"Long description of this display."`
	Categories  []int  `json:"categories,omitempty" doc:"Category ids for this display."`
	Value       Value  `json:"value" doc:"Cell meaning and conversion for this display."`
	View        View   `json:"view,omitzero" doc:"Display settings for this display."`
	X           *Value `json:"x,omitempty" doc:"Column axis display, when it differs."`
	Y           *Value `json:"y,omitempty" doc:"Row axis display, when it differs."`
}

// Data is how cells are stored.
type Data struct {
	Bits   int    `json:"bits" doc:"Cell width in bits." enum:"8|16|32"`
	Endian string `json:"endian,omitempty" doc:"Byte order of cells wider than 8 bits." enum:"big|little"`
	Signed bool   `json:"signed,omitzero" doc:"Two's complement integers."`
	Float  bool   `json:"float,omitzero" doc:"IEEE 754 floating point."`
}

// Value is what cells mean.
type Value struct {
	Description string     `json:"description,omitempty" doc:"Description of the quantity."`
	Units       string     `json:"units,omitempty" doc:"Physical units."`
	Precision   int        `json:"precision" doc:"Decimal places shown."`
	Conversion  Conversion `json:"conversion,omitzero" doc:"Raw to physical conversion. Omitted is identity (factor 1, offset 0)."`
	Min         *float64   `json:"min,omitempty" doc:"Lowest value shown (display units). Omitted when the source has none or only the default raw span. KP stores the raw pair; read and write convert with the conversion."`
	Max         *float64   `json:"max,omitempty" doc:"Highest value shown (display units). Omitted when the source has none or only the default raw span. KP stores the raw pair; read and write convert with the conversion."`
}

func (v *Value) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var t any
	if err := d.Decode(&t); err != nil {
		return err
	}
	type value struct {
		Description string      `json:"description,omitempty"`
		Units       string      `json:"units,omitempty"`
		Precision   int         `json:"precision"`
		Conversion  *Conversion `json:"conversion,omitempty"`
		Min         *float64    `json:"min,omitempty"`
		Max         *float64    `json:"max,omitempty"`
	}
	var x value
	if err := canon.FromTree(t, &x); err != nil {
		return err
	}
	*v = Value{Description: x.Description, Units: x.Units, Precision: x.Precision, Min: x.Min, Max: x.Max, Conversion: Conversion{Factor: 1}}
	if x.Conversion != nil {
		v.Conversion = *x.Conversion
	}
	return nil
}

// Conversion turns a raw cell into a physical value: factor * raw + offset.
// JSON omits factor 1 and offset 0; a missing factor reads as 1.
type Conversion struct {
	Factor     float64 `json:"factor,omitempty" doc:"Multiplier. Omitted is 1."`
	Offset     float64 `json:"offset,omitempty" doc:"Added after the multiplication. Omitted is 0."`
	Reciprocal bool    `json:"reciprocal,omitzero" doc:"Physical value is factor/raw + offset."`
}

func (c Conversion) IsZero() bool {
	return !c.Reciprocal && c.Factor == 1 && c.Offset == 0
}

func (c Conversion) MarshalJSON() ([]byte, error) {
	// Helper fields keep typed float spelling (5.0, not 5) through canon.
	type conv struct {
		Factor     *float64 `json:"factor,omitempty"`
		Offset     *float64 `json:"offset,omitempty"`
		Reciprocal bool     `json:"reciprocal,omitzero"`
	}
	var o conv
	if c.Factor != 1 {
		f := c.Factor
		o.Factor = &f
	}
	if c.Offset != 0 {
		off := c.Offset
		o.Offset = &off
	}
	o.Reciprocal = c.Reciprocal
	b, err := canon.Marshal(o)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b), nil
}

func (c *Conversion) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*c = Conversion{Factor: 1}
	for k, v := range raw {
		var err error
		switch k {
		case "factor":
			err = json.Unmarshal(v, &c.Factor)
		case "offset":
			err = json.Unmarshal(v, &c.Offset)
		case "reciprocal":
			err = json.Unmarshal(v, &c.Reciprocal)
		default:
			return fmt.Errorf("unknown field %q", k)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// View holds display settings.
type View struct {
	Radix      int  `json:"radix,omitzero" doc:"Number base shown (WinOLS Radix: 10, 16 or 2)."`
	Difference bool `json:"difference,omitzero" doc:"Show the difference to the original."`
	Percent    bool `json:"percent,omitzero" doc:"Show the difference in percent."`
	Original   bool `json:"original,omitzero" doc:"WinOLS ignore-factor view (HelpEn bOriginal)."`
}

// Axis gives the axis points of a curve or map.
type Axis struct {
	Source    string    `json:"source" doc:"image: read from the image; ordinal: 1, 2, 3; editable: fixed values (KP \"Free editable\"); unknown: an unnamed KP datasource (written back as ordinal)." enum:"image|ordinal|editable|unknown"`
	Stored    string    `json:"stored,omitempty" doc:"How image values are stored: absolute; add: prefix sum of raw values; subtract: 2^bits minus the sum of the remaining raw values; backwards: absolute values in reverse image order (docs/kp-format.md)." enum:"absolute|add|subtract|backwards"`
	Address   *Addr     `json:"address,omitempty" doc:"File offset of the first axis point, for image axes."`
	CPU       *Addr     `json:"cpu,omitempty" doc:"ECU/CPU address of the first axis point when known (A2L/DAMOS before lowering; WinOLS DataAddr.Cpu). Omitted when unknown."`
	Data      *Data     `json:"data,omitempty" doc:"Axis-point storage, for image and editable axes."`
	Value     Value     `json:"value" doc:"Axis-point meaning and conversion."`
	View      View      `json:"view,omitzero" doc:"Display settings."`
	Backwards bool      `json:"backwards,omitzero" doc:"WinOLS bRueckwaerts / bBackwards: show the axis in descending order; storage is unchanged."`
	Header    int       `json:"header,omitzero" doc:"Header bytes before the axis data (WinOLS DataHeader, unconfirmed); usually a point count."`
	Signature *int      `json:"signature,omitempty" doc:"Marker value WinOLS associates with the axis (SignatureByte; unconfirmed); omitted when none."`
	Values    []float64 `json:"values,omitempty" doc:"Fixed axis points in display units, for editable axes. KP packs them as consecutive elements in the axis DataOrg, zero-padded to 4 bytes per point."`
}

// Addr is a file offset, written as a hex string ("0x13D52").
type Addr uint32

func (a Addr) MarshalJSON() ([]byte, error) { return json.Marshal(fmt.Sprintf("0x%X", uint32(a))) }

func (a *Addr) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	h, ok := strings.CutPrefix(s, "0x")
	v, err := strconv.ParseUint(h, 16, 32)
	if !ok || err != nil || h == "" || h[0] == '+' {
		return fmt.Errorf("address %q is not a hex string like \"0x13D52\"", s)
	}
	*a = Addr(v)
	return nil
}

func (Addr) jsonSchema() map[string]any {
	return map[string]any{"type": "string", "pattern": "^0x[0-9A-Fa-f]{1,8}$"}
}

func AddrOf(a Addr) *Addr { return &a }

// AssignKeys sets the Key of each object that has none from its ID (see
// Object.Key). A blank id leaves the key blank. A repeated key is kept.
func (m *Model) AssignKeys() {
	for _, o := range m.Objects {
		if o.Key != "" || strings.TrimSpace(o.ID) == "" {
			continue
		}
		o.Key = o.ID
	}
}

// Check reports structural errors that the schema can't express.
func (m *Model) Check() error {
	if m.Schema != SchemaID {
		return fmt.Errorf("schema %q, want %q", m.Schema, SchemaID)
	}
	if p := m.Provenance; p != nil && p.Origin != "" && !slices.Contains(Origins, p.Origin) {
		return fmt.Errorf("provenance origin %q, want one of %s", p.Origin, strings.Join(Origins, ", "))
	}
	if p := m.Provenance; p != nil && p.Reference != nil {
		r := p.Reference
		if p.Origin != "detected" {
			return fmt.Errorf("provenance reference on origin %q, want detected", p.Origin)
		}
		if r.Origin == "detected" || !slices.Contains(Origins, r.Origin) {
			return fmt.Errorf("provenance reference origin %q, want damos, a2l, or handmade", r.Origin)
		}
		if r.Agree[0] < 0 || r.Agree[0] > r.Agree[1] {
			return fmt.Errorf("provenance reference agree %d/%d", r.Agree[0], r.Agree[1])
		}
	}
	for i, o := range m.Objects {
		if o == nil {
			return fmt.Errorf("objects[%d] is null", i)
		}
		if err := o.checkLint(); err != nil {
			return fmt.Errorf("objects[%d]: %w", i, err)
		}
	}
	return nil
}

func knownLint(rule string) bool {
	switch rule {
	case "DS01", "DS02", "DS03", "AX01", "AX02", "XR01", "MP01", "MP02", "RC01", "RC02":
		return true
	}
	return false
}

func (o *Object) checkLint() error {
	for _, e := range o.Nolint {
		rule, reason, ok := strings.Cut(e, ":")
		rule, reason = strings.TrimSpace(rule), strings.TrimSpace(reason)
		if !ok || reason == "" {
			return fmt.Errorf("nolint %q, want RULE: reason", e)
		}
		if !knownLint(rule) {
			return fmt.Errorf("nolint %q: unknown rule", e)
		}
	}
	return nil
}
