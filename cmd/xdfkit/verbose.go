package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/pflag"
	"go.nyet.org/xdfkit/api"
	"go.nyet.org/xdfkit/kp"
)

// addVerbose registers -v / --verbose as a count (-v, -vv, -vvv).
func addVerbose(fs *pflag.FlagSet, verbose *int) {
	fs.CountVarP(verbose, "verbose", "v", "increase verbosity (-v, -vv, -vvv)")
}

// logConvertStart prints high-level input facts at -v and above.
func logConvertStart(w io.Writer, path string, data []byte, verbose int) {
	if verbose < 1 || w == nil {
		return
	}
	fmt.Fprintf(w, "input: %s (%d bytes)\n", path, len(data))
	kind := api.Detect(data)
	fmt.Fprintf(w, "detect: %s\n", kind)
	if kind != api.KP || len(data) < 0x18 {
		return
	}
	id := int32(binary.LittleEndian.Uint32(data[0x10:]))
	f := &kp.File{HeaderID: id, HeaderLen: int32(binary.LittleEndian.Uint32(data[0x14:]))}
	fmt.Fprintf(w, "kp headerId=%d layout=%v defaults=%q\n", id, f.Layout(), f.DefaultsKey())
}

// logConvertErr prints parse diagnostics. -vv hex around the fault; -vvv also
// dumps the start of the file.
func logConvertErr(w io.Writer, data []byte, err error, verbose int) {
	if verbose < 1 || w == nil || err == nil {
		return
	}
	var pe *kp.ParseError
	if !errors.As(err, &pe) {
		fmt.Fprintf(w, "error: %v\n", err)
		return
	}
	fmt.Fprintf(w, "parse error: %v\n", pe)
	if pe.InMapBlock {
		fmt.Fprintf(w, "note: offset is in the inflated intern map block, not the KP file\n")
	}
	if verbose >= 2 && len(pe.Context) > 0 {
		fmt.Fprintf(w, "context @0x%x..0x%x (fault @0x%x):\n",
			pe.ContextOff, pe.ContextOff+len(pe.Context), pe.Pos)
		dumpHex(w, pe.Context, pe.ContextOff, pe.Pos)
	}
	if verbose >= 3 && len(data) > 0 {
		n := 0x100
		if n > len(data) {
			n = len(data)
		}
		fmt.Fprintf(w, "file head 0x0..0x%x:\n", n)
		dumpHex(w, data[:n], 0, -1)
	}
}

func dumpHex(w io.Writer, b []byte, base, mark int) {
	d := hex.Dumper(w)
	defer d.Close()
	// hex.Dumper always starts at 0; print a base prefix line when needed.
	if base != 0 {
		fmt.Fprintf(w, "(offsets below are relative; add 0x%x)\n", base)
	}
	if mark >= base && mark < base+len(b) {
		fmt.Fprintf(w, "(fault at relative 0x%x)\n", mark-base)
	}
	_, _ = d.Write(b)
}
