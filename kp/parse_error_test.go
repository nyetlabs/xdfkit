package kp

import (
	"encoding/binary"
	"testing"
)

func TestParseErrorHeader(t *testing.T) {
	unknown := issue26Prefix()
	binary.LittleEndian.PutUint32(unknown[0x10:], 400)
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"issue26", issue26Prefix(), "@0xb6 header 383 headerLen 18090 headerBody: missing terminator 1 (got 0x6f15ec4)"},
		{"unknown", unknown, "@0x18 fixedHeader: unknown kp header 400"},
	} {
		_, err := Parse(tc.data)
		if err == nil {
			t.Fatalf("%s: want parse error", tc.name)
		}
		if err.Error() != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, err.Error(), tc.want)
		}
	}
}

// issue26Prefix rebuilds the first 0xc0 bytes from nyetlabs/xdfkit#26.
func issue26Prefix() []byte {
	var b []byte
	putStr := func(s string) {
		n := make([]byte, 4)
		binary.LittleEndian.PutUint32(n, uint32(len(s)))
		b = append(append(append(b, n...), s...), 0)
	}
	putStr("WinOLS File")
	b = binary.LittleEndian.AppendUint32(b, 383)
	b = binary.LittleEndian.AppendUint32(b, 18090)
	b = append(b, make([]byte, 0x60-len(b))...)
	putStr("WinOLS (Porsche 911 Turbo).kp")
	putStr("OLS 5.0 (Windows)")
	b = append(b, make([]byte, 0xc0-len(b))...)
	binary.LittleEndian.PutUint32(b[0xa0:], 49)
	copy(b[0xb0:], []byte{0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0xc4, 0x5e, 0xf1, 0x06})
	return b
}
