package kp

import (
	"encoding/binary"
	"math"
	"strconv"
)

// OLS5 is the forward record walk for 5xx and 8xx. Read-only.
// Trailer and MarkedExtra lengths come from ols5SizesFor (50x vs other 5xx;
// 8xx variable MarkedExtra / TailPad size recovery lives in ols5_scan.go).

type ols5MapExtra struct {
	CommentPre     Hex // after CommentFlag: 12 bytes, or 16 on 859 (unconfirmed)
	MarkedExtra    Hex // length from ols5SizesFor (0 = scan), when Marked != 0
	NameExtra      [2]int32
	IDPad4         [4]int32 // replaces IDPad/IDFlag/IDState (unconfirmed)
	RangePad       [12]int32
	ImageSizeExtra int32 // 859: dword after ImageSizePad before Addr2 (unconfirmed)
	PreX           int32 // 855: dword before axis X when == preXMagic; peek, not by HeaderID
}

const preXMagic = 0x800000 // 855-class marker before axis X (unconfirmed meaning)

type ols5AxisExtra struct {
	ValueMid   [3]int32 // between axis description and units (unconfirmed)
	ID         string   // after SignatureByte, no NUL (5xx; unconfirmed)
	IDPad      [2]int32
	IDCode     [3]int32 // 8xx: replaces ID string + IDPad (unconfirmed; often -1,0,0 or 2,0,0)
	TailPad    Hex      // 8xx: 20 bytes after each axis (unconfirmed)
	SignedRaw  int32    // 8xx: raw Axis.Signed byte when structured; unconfirmed
	ValuesBlob Hex      // 8xx: opaque Signed-through-IDCode when Values layout drifts (unconfirmed)
}

// Side maps keep OLS5 residue without widening the exported Map/Axis JSON yet.
var ols5Maps = map[*Map]*ols5MapExtra{}
var ols5Axes = map[*Axis]*ols5AxisExtra{}

func (m *Map) ols5() *ols5MapExtra {
	if e := ols5Maps[m]; e != nil {
		return e
	}
	e := &ols5MapExtra{}
	ols5Maps[m] = e
	return e
}

func (a *Axis) ols5() *ols5AxisExtra {
	if e := ols5Axes[a]; e != nil {
		return e
	}
	e := &ols5AxisExtra{}
	ols5Axes[a] = e
	return e
}

// readOLS5Maps reads the intern map list. Header 859 may claim more maps than
// the block holds (enum MarkedExtra sizing); stop at the post-maps stub.
func readOLS5Maps(c *codec, p *Project) {
	var n int32
	c.i32(&n)
	p.Maps = make([]*Map, 0, n)
	for i := 0; i < int(n); i++ {
		if ols5PostMapsStubAt(c.b, c.pos) {
			break
		}
		m := &Map{}
		old := c.enter("[" + strconv.Itoa(i) + "]")
		m.codeOLS5(c)
		m.check(c)
		c.path = old
		m.Index = i
		p.Maps = append(p.Maps, m)
	}
	if !c.enc {
		checkMapsImageSize(c, p.Maps)
	}
}

func (m *Map) codeOLS5(c *codec) {
	if c.enc {
		c.fail("OLS5 map encode is not supported yet")
	}
	lay := ols5MapLayout{commentPre: 12}
	switch {
	case c.headerID == 859:
		lay = ols5MapLayout{commentPre: 16, imageSizeExtra: true, preXPeek: true}
	case is8xx(c.headerID):
		lay.preXPeek = true
	}
	m.codeOLS5Map(c, lay)
}

// ols5MapLayout is the small per-header delta on the shared OLS5 map body.
type ols5MapLayout struct {
	commentPre     int
	imageSizeExtra bool
	preXPeek       bool // 8xx: consume PreX when next dword is preXMagic
}

func (m *Map) codeOLS5Map(c *codec, lay ols5MapLayout) {
	ex := m.ols5()
	c.u8(&m.Marked)
	c.i32(&m.LinkID)
	c.field("comment", func() { c.str(&m.Comment) })
	c.u8(&m.CommentFlag)
	c.raw(&ex.CommentPre, lay.commentPre)
	if m.Marked != 0 {
		n := c.sizes.MarkedExtra
		if n == 0 {
			// 8xx: sizes.MarkedExtra is 0; recover length (ols5_scan.go).
			n = ols5MarkedExtra8xx(c)
		}
		c.field("markedExtra", func() { c.raw(&ex.MarkedExtra, n) })
		if c.sizes.MarkedExtra == 0 {
			// Long comments sit after MarkedExtra (empty Comment above stays empty).
			c.field("comment", func() { ols5CommentAfterMarked8xx(c, m) })
		}
	}
	c.field("name", func() { c.strOLS5Name(&m.Name) })
	c.i32(&ex.NameExtra[0])
	c.i32(&ex.NameExtra[1])
	c.i32((*int32)(&m.Type))
	c.i32(&m.RWin)
	c.i32((*int32)(&m.DataOrg))
	c.i32(&m.Width)
	c.i32(&m.Radix)
	c.i32(&m.FolderID)
	c.field("id", func() { c.strOLS5ID(&m.ID) })
	for i := range ex.IDPad4 {
		c.i32(&ex.IDPad4[i])
	}
	for i := range m.Range {
		for j := range m.Range[i] {
			var f float64
			c.f64(&f)
			m.Range[i][j] = int64(math.Round(f))
		}
	}
	for i := range ex.RangePad {
		c.i32(&ex.RangePad[i])
	}
	c.bool(&m.Reciprocal)
	c.bool(&m.Signed)
	c.bool(&m.Difference)
	c.bool(&m.Percent)
	c.i32(&m.Cols)
	c.i32(&m.Rows)
	c.i32(&m.Cursor[0])
	c.i32(&m.Cursor[1])
	c.i32(&m.Precision)
	c.field("value", func() { c.valueOLS5Map(&m.Value) })
	c.u32(&m.Start)
	c.u32(&m.End)
	c.i32(&m.ImageSize)
	c.i32(&m.ImageSizePad[0])
	c.i32(&m.ImageSizePad[1])
	if lay.imageSizeExtra {
		c.i32(&ex.ImageSizeExtra)
	}
	c.u32(&m.Addr2)
	c.i32(&m.Addr2Flags[0])
	c.i32(&m.Addr2Flags[1])
	c.i32(&m.Addr2ImageSize)
	c.i32(&m.Addr2Pad)
	if lay.preXPeek && c.pos+4 <= len(c.b) &&
		binary.LittleEndian.Uint32(c.b[c.pos:]) == preXMagic {
		c.i32(&ex.PreX)
	}
	m.X = new(Axis)
	m.Y = new(Axis)
	c.field("x", func() { m.X.codeOLS5(c, false) })
	c.field("y", func() { m.Y.codeOLS5(c, true) })
	c.i32(&m.Original)
	c.i16(&m.YPad)
	c.i32(&m.StoredCols)
	c.i32(&m.StoredRows)
	c.i32(&m.ViewMode)
	c.u8(&m.ViewFlags[0])
	c.u8(&m.ViewFlags[1])
	c.f64(&m.View2DScale[0])
	c.f64(&m.View2DScale[1])
	c.i32(&m.View2DRef)
	c.u8(&m.ViewFlag)
	c.f64(&m.View3DRotation[0])
	c.f64(&m.View3DRotation[1])
	c.f64(&m.ViewScale)
	c.i32(&m.ViewScaleRef)
	c.f64(&m.ViewOffset)
	c.raw(&m.Term2, 2)
}

// codeOLS5 walks one OLS5 axis. last is true for Y (TailPad must precede map view fields).
func (a *Axis) codeOLS5(c *codec, last bool) {
	if c.enc {
		c.fail("OLS5 axis encode is not supported yet")
	}
	ex := a.ols5()
	c.field("description", func() { c.strRaw(&a.Value.Description) })
	for i := range ex.ValueMid {
		c.i32(&ex.ValueMid[i])
	}
	c.field("units", func() { c.strRaw(&a.Value.Units) })
	c.f64(&a.Value.Factor)
	c.f64(&a.Value.Offset)
	c.i32((*int32)(&a.DataSource))
	c.u32(&a.Addr)
	c.i32((*int32)(&a.DataOrg))
	c.i32(&a.Width)
	c.i32(&a.Radix)
	c.mirrorI32(&a.Backwards)
	c.raw(&a.BackwardsPad, 9)
	c.bool(&a.Reciprocal)
	c.i32(&a.Precision)
	if is8xx(c.headerID) {
		c.code8xxAxisTail(a, ex, last)
		return
	}
	c.bool(&a.Signed)
	c.hexBytes(&a.Values, 4)
	c.i32(&a.DataHeader)
	c.i32(&a.SignatureByte)
	c.field("id", func() { c.strRaw(&ex.ID) })
	c.i32(&ex.IDPad[0])
	c.i32(&ex.IDPad[1])
}

func (c *codec) valueOLS5Map(v *Value) {
	c.field("description", func() { c.strRaw(&v.Description) })
	c.field("units", func() { c.strRaw(&v.Units) })
	c.f64(&v.Factor)
	c.f64(&v.Offset)
}

// strOLS5ID reads Map.ID. Length 0 still has a trailing NUL (unlike Comment);
// negative empty lengths follow strOpt unchanged.
func (c *codec) strOLS5ID(p *string) {
	var n int32
	if c.pos+4 <= len(c.b) {
		n = int32(binary.LittleEndian.Uint32(c.b[c.pos:]))
	}
	c.str(p)
	if n == 0 && c.pos < len(c.b) && c.b[c.pos] == 0 {
		c.take(1)
	}
}

func (c *codec) strOLS5Name(p *string) {
	var n int32
	c.i32(&n)
	if n <= 0 {
		c.take(4)
		*p = ""
		return
	}
	if int(n) > len(c.b)-c.pos {
		c.pos -= 4
		c.fail("bad name length %d", n)
	}
	*p = latin9(c.take(int(n)))
	if c.take(1)[0] != 0 {
		c.pos--
		c.fail("name not NUL terminated")
	}
	c.take(3)
}
