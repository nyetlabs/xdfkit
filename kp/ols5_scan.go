package kp

import "encoding/binary"

// OLS5 look-ahead / resync helpers. These recover sizes when a length field or
// record grammar is not known yet (not the intended WinOLS forward walk).
// Prefer replacing with length-prefixed walks when RE finds the real layout.

func i32At(b []byte, i int) int32 {
	return int32(binary.LittleEndian.Uint32(b[i:]))
}

func zerosAt(b []byte, i, n int) bool {
	for _, v := range b[i : i+n] {
		if v != 0 {
			return false
		}
	}
	return true
}

// ols5PostMapsStubAt reports the short marked-style trailer OLS5 leaves after
// the maps (temic/Test: Marked=1, LinkID=-1, then zeros / -1, ~73 bytes).
func ols5PostMapsStubAt(b []byte, i int) bool {
	left := len(b) - i
	if left <= 0 || left > 96 {
		return false
	}
	if i+5 > len(b) || b[i] > 1 {
		return false
	}
	if i32At(b, i+1) != -1 {
		return false
	}
	// Stub has no room for a full map (name + axes + view fields).
	return left < 200
}

// code8xxAxisTail reads Signed through TailPad for 8xx. The common form is a
// 1-byte Signed flag, Values/DataHeader/SignatureByte, a 3×int32 IDCode, then a
// 20-byte TailPad (0,0,-1,0,0). When that does not land on TailPad, the
// intervening bytes are kept opaque up to the next TailPad (DMDDLWS-class;
// 859 may embed enum label tables before TailPad).
func (c *codec) code8xxAxisTail(a *Axis, ex *ols5AxisExtra, last bool) {
	start := c.pos
	if try8xxAxisTailStructured(c, a, ex) {
		if c.headerID != 859 || ols5AxisTailAfterOK(c.b, c.pos+20, last) {
			c.raw(&ex.TailPad, 20)
			return
		}
		reset8xxAxisTail(a, ex)
	}
	c.pos = start
	const window = 128
	tailAt := find8xxAxisTailPad(c.b, c.pos+25, window)
	if tailAt < 0 {
		tailAt = find8xxAxisTailPad(c.b, c.pos+1, window)
	}
	if tailAt >= 0 && tailAt-c.pos < 20 {
		tailAt = -1
	}
	if c.headerID == 859 {
		if tailAt < 0 || !ols5AxisTailAfterOK(c.b, tailAt+20, last) {
			tailAt = find8xxAxisTailPadAfter(c.b, c.pos+8, 2048, last)
		}
	}
	if tailAt < 0 {
		c.fail("8xx axis TailPad not found")
	}
	var b byte
	c.u8(&b)
	ex.SignedRaw = int32(b)
	a.Signed = b != 0
	if c.pos < tailAt {
		c.raw(&ex.ValuesBlob, tailAt-c.pos)
	}
	c.raw(&ex.TailPad, 20)
}

// reset8xxAxisTail clears Signed-through-IDCode trial state; keeps ValueMid/ID.
func reset8xxAxisTail(a *Axis, ex *ols5AxisExtra) {
	ex.SignedRaw = 0
	ex.IDCode = [3]int32{}
	ex.TailPad = nil
	ex.ValuesBlob = nil
	a.Signed, a.Values, a.DataHeader, a.SignatureByte = false, nil, 0, 0
}

// ols5AxisTailAfterOK reports that bytes after a TailPad match last:
// Y → Original/stored/Term2; X → a later Y-end TailPad with enough room between.
func ols5AxisTailAfterOK(b []byte, after int, last bool) bool {
	if last {
		return ols5AfterYAt(b, after)
	}
	return find8xxAxisTailPadAfter(b, after, 800, true) >= 0
}

func try8xxAxisTailStructured(c *codec, a *Axis, ex *ols5AxisExtra) bool {
	pos0 := c.pos
	var b byte
	c.u8(&b)
	if c.pos+4 > len(c.b) {
		c.pos = pos0
		return false
	}
	n := int(i32At(c.b, c.pos))
	if n < 0 || n > 1<<20 || (n%4 != 0 && n != 0) {
		c.pos = pos0
		return false
	}
	ex.SignedRaw = int32(b)
	a.Signed = b != 0
	c.hexBytes(&a.Values, 4)
	c.i32(&a.DataHeader)
	c.i32(&a.SignatureByte)
	for i := range ex.IDCode {
		c.i32(&ex.IDCode[i])
	}
	if !is8xxAxisTailPad(c.b, c.pos) {
		c.pos = pos0
		reset8xxAxisTail(a, ex)
		return false
	}
	return true
}

func is8xxAxisTailPad(b []byte, i int) bool {
	if i < 0 || i+20 > len(b) {
		return false
	}
	return i32At(b, i) == 0 &&
		i32At(b, i+4) == 0 &&
		i32At(b, i+8) == -1 &&
		i32At(b, i+12) == 0 &&
		i32At(b, i+16) == 0
}

func tailWindowEnd(b []byte, from, window int) int {
	end := from + window
	if end > len(b)-20 {
		end = len(b) - 20
	}
	return end
}

// find8xxAxisTailPad finds the 20-byte TailPad (0,0,-1,0,0) at or after from.
func find8xxAxisTailPad(b []byte, from, window int) int {
	end := tailWindowEnd(b, from, window)
	for i := from; i <= end; i++ {
		if is8xxAxisTailPad(b, i) {
			return i
		}
	}
	return -1
}

// find8xxAxisTailPadAfter finds a TailPad whose following bytes match last:
// true → Original / stored size (Y); false → first pad that is followed by a
// Y-end (X). First-not-last avoids IDCode false pads just before Y.
func find8xxAxisTailPadAfter(b []byte, from, window int, last bool) int {
	end := tailWindowEnd(b, from, window)
	if last {
		for i := from; i <= end; i++ {
			if is8xxAxisTailPad(b, i) && ols5AfterYAt(b, i+20) {
				return i
			}
		}
		return -1
	}
	const minY = 80
	for i := from; i <= end; i++ {
		if !is8xxAxisTailPad(b, i) {
			continue
		}
		y := find8xxAxisTailPadAfter(b, i+20, end-(i+20), true)
		if y >= 0 && y-(i+20) >= minY {
			return i
		}
	}
	return -1
}

// ols5AfterYAt reports Original (0/1), small StoredCols/StoredRows, and Term2
// 01 01 at the usual view-field offset (rejects enum/IDCode false pads).
func ols5AfterYAt(b []byte, i int) bool {
	const viewFields = 77 // Original through ViewOffset
	if i < 0 || i+viewFields+2 > len(b) {
		return false
	}
	orig := i32At(b, i)
	if orig != 0 && orig != 1 {
		return false
	}
	sc := i32At(b, i+6)
	sr := i32At(b, i+10)
	if sc < 0 || sc > maxMapDim || sr < 0 || sr > maxMapDim {
		return false
	}
	t := i + viewFields
	return b[t] == 1 && b[t+1] == 1
}

// ols5MarkedExtra8xx returns the marked-block size for 8xx by finding the
// following strOLS5Name. Prefer 73 (non-empty name, long comment, or a true
// empty name). 859 packs embed enum label tables in MarkedExtra (often >256,
// seen over 90KiB); those skip the empty-name prefer and use a trailer-gated
// name scan. When a long comment sits between MarkedExtra and the name, land
// on the comment (ols5CommentAfterMarked8xx reads it next).
func ols5MarkedExtra8xx(c *codec) int {
	const prefer = 73
	if ols5NonEmptyNameAt(c.b, c.pos+prefer) {
		return prefer
	}
	if ols5CommentThenNameAt(c.b, c.pos+prefer) {
		return prefer
	}
	// Empty name at +73 is the common MarkedExtra end. 859 enum tables also
	// have zeros that look like an empty name plus Type/RWin/…; only treat as
	// real when the next trailer-gated name sits about one map away (~750).
	if ols5EmptyNameAt(c.b, c.pos+prefer) {
		if c.headerID != 859 {
			return prefer
		}
		if ols5EmptyNameMapHeadAt(c.b, c.pos+prefer) {
			near := ols5MarkedExtraTrailerOrg(c.b, c.pos, prefer+1, 900)
			if near >= 0 {
				return prefer
			}
		}
	}
	// Comment-then-name stays near MarkedExtra (nl<=2000). A wide comment
	// scan falsely matches deep into later maps; keep it capped. Trailer
	// scan may run far on 859 enum tables (seen over 90KiB).
	maxComment := 256
	maxTrailer := 256
	if c.headerID == 859 {
		maxComment = 1024
		maxTrailer = len(c.b) - c.pos - 64
		if maxTrailer > 256*1024 {
			maxTrailer = 256 * 1024
		}
		if maxTrailer < 8 {
			maxTrailer = 8
		}
	}
	for n := 8; n <= maxComment; n++ {
		if ols5CommentThenNameAt(c.b, c.pos+n) {
			return n
		}
	}
	if c.headerID == 859 {
		if n := ols5MarkedExtraTrailerOrg(c.b, c.pos, 8, maxTrailer); n >= 0 {
			return n
		}
	} else {
		for n := 8; n <= maxTrailer; n++ {
			if ols5NonEmptyNameAt(c.b, c.pos+n) {
				return n
			}
		}
	}
	c.fail("8xx marked block: name not found")
	return 0
}

// ols5MarkedExtraTrailerOrg finds the first trailer-gated IdName with a
// plausible map head in [from, max]. max <= 0 means no upper bound beyond buf.
func ols5MarkedExtraTrailerOrg(b []byte, pos, from, max int) int {
	if max <= 0 || max > len(b)-pos-64 {
		max = len(b) - pos - 64
	}
	if max < from {
		return -1
	}
	for n := from; n <= max; n++ {
		if ols5MarkedTrailerNameAt(b, pos+n) && ols5NameMapHeadAt(b, pos+n) {
			return n
		}
	}
	return -1
}

// ols5MarkedTrailerAt reports 0xffffffff and a run of zeros immediately before i
// (8xx MarkedExtra trailer; gap length varies slightly).
func ols5MarkedTrailerAt(b []byte, i int) bool {
	for zeros := 16; zeros <= 24; zeros++ {
		if i < zeros+4 {
			continue
		}
		if i32At(b, i-zeros-4) != -1 {
			continue
		}
		if zerosAt(b, i-zeros, zeros) {
			return true
		}
	}
	return false
}

// ols5MarkedTrailerNameAt is a non-empty IdName with a MarkedExtra trailer before it.
func ols5MarkedTrailerNameAt(b []byte, i int) bool {
	return ols5NonEmptyNameAt(b, i) && ols5MarkedTrailerAt(b, i)
}

func ols5NonEmptyNameAt(b []byte, i int) bool {
	if i < 0 || i+8 > len(b) {
		return false
	}
	return i32At(b, i) > 0 && ols5NameAt(b, i)
}

// ols5NameMapHeadAt reports NameExtra and Type/RWin/DataOrg/Width/Radix after an IdName.
func ols5NameMapHeadAt(b []byte, i int) bool {
	if !ols5NameAt(b, i) {
		return false
	}
	nl := int(i32At(b, i))
	p := i + 8
	if nl > 0 {
		p = i + 4 + nl + 1 + 3
	}
	if p+28 > len(b) {
		return false
	}
	typ := i32At(b, p+8)
	rwin := i32At(b, p+12)
	dorg := i32At(b, p+16)
	width := i32At(b, p+20)
	radix := i32At(b, p+24)
	switch Org(typ) {
	case OrgSingle, OrgOneD, OrgTwoD, OrgTwoDInv:
	default:
		return false
	}
	if rwin < 0 || rwin > 3 || dorg < 1 || dorg > 7 || width < 1 || width > 8 {
		return false
	}
	return radix == 10 || radix == 16 || radix == 2
}

// ols5EmptyNameMapHeadAt is an empty IdName followed by a plausible map head.
func ols5EmptyNameMapHeadAt(b []byte, i int) bool {
	return ols5EmptyNameAt(b, i) && ols5NameMapHeadAt(b, i)
}

// ols5EmptyNameAt is length 0 plus 4 zero pad bytes (not a bare -1 word).
func ols5EmptyNameAt(b []byte, i int) bool {
	if i < 0 || i+8 > len(b) {
		return false
	}
	return i32At(b, i) == 0 && zerosAt(b, i+4, 4)
}

// ols5CommentThenNameAt reports a long length-prefixed comment, optional zero
// pad, then an IdName (strOLS5Name).
func ols5CommentThenNameAt(b []byte, i int) bool {
	if i < 0 || i+8 > len(b) {
		return false
	}
	nl := int(i32At(b, i))
	if nl < 40 || nl > 2000 || i+4+nl > len(b) {
		return false
	}
	body := b[i+4 : i+4+nl]
	if body[0] < 'A' || (body[0] > 'Z' && body[0] < 'a') || body[0] > 'z' {
		return false
	}
	for _, ch := range body {
		if ch < 0x20 && ch != 0x09 && ch != 0x0a && ch != 0x0d {
			return false
		}
	}
	return ols5NameAfterPad(b, i+4+nl) >= 0
}

// ols5NameAfterPad returns the zero-pad length before a non-empty strOLS5Name, or -1.
func ols5NameAfterPad(b []byte, i int) int {
	for pad := 0; pad <= 16 && i+pad+8 <= len(b); pad++ {
		if !zerosAt(b, i, pad) {
			continue
		}
		nl := int(i32At(b, i+pad))
		if nl > 0 && ols5NameAt(b, i+pad) {
			return pad
		}
	}
	return -1
}

// ols5CommentAfterMarked8xx reads an optional comment string after MarkedExtra.
func ols5CommentAfterMarked8xx(c *codec, m *Map) {
	if c.pos+4 > len(c.b) {
		return
	}
	nl := int(i32At(c.b, c.pos))
	if nl < 40 || nl > 2000 || c.pos+4+nl > len(c.b) {
		return
	}
	pad := ols5NameAfterPad(c.b, c.pos+4+nl)
	if pad < 0 {
		return
	}
	c.strRaw(&m.Comment) // no NUL; pad zeros (often 13) follow before Name
	if pad > 0 {
		c.take(pad)
	}
}

// ols5NameAt reports whether offset i begins a strOLS5Name value.
func ols5NameAt(b []byte, i int) bool {
	if i < 0 || i+8 > len(b) {
		return false
	}
	nl := int(i32At(b, i))
	if nl <= 0 {
		// empty: length word plus 4 pad bytes
		return true
	}
	if nl > 512 || i+4+nl+1+3 > len(b) {
		return false
	}
	if b[i+4+nl] != 0 {
		return false
	}
	if !zerosAt(b, i+4+nl+1, 3) {
		return false
	}
	for _, ch := range b[i+4 : i+4+nl] {
		if ch < 0x20 && ch != 0x09 {
			return false
		}
	}
	return true
}
