package corpus

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

func TestGroup(t *testing.T) {
	cases := []struct{ name, group string }{
		{"8N0906018CH-0005", "8N0906018"},
		{"0261208376-299BFK41", "0261208376"},
		{"0261204790-61103602", "0261204790"},
		{"SHORT-1", "SHORT"},
	}
	for _, c := range cases {
		if got := Group(c.name); got != c.group {
			t.Errorf("%s: %s, want %s", c.name, got, c.group)
		}
	}
}

// TestImages checks every manifest row against its image, which also proves
// the corpus fetch in CI.
func TestImages(t *testing.T) {
	c := Open(t)
	if len(c.Images) == 0 {
		t.Fatal("empty manifest")
	}
	for _, im := range c.Images {
		data, err := os.ReadFile(c.Path(im.Name))
		if err != nil {
			t.Error(err)
			continue
		}
		sum := sha256.Sum256(data)
		if len(data) != im.Size || hex.EncodeToString(sum[:]) != im.SHA256 {
			t.Errorf("%s: size or SHA-256 differs from corpus.tsv", im.Name)
		}
		if got, ok := c.BySHA256(im.SHA256); !ok || got.Name != im.Name {
			t.Errorf("%s: BySHA256 lookup failed", im.Name)
		}
		if got, ok := c.ByName(im.Name); !ok || got.SHA256 != im.SHA256 {
			t.Errorf("%s: ByName lookup failed", im.Name)
		}
	}
}
