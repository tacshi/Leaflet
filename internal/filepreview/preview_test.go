package filepreview

import (
	"errors"
	"golang.org/x/text/encoding/simplifiedchinese"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		name, lang string
		b          []byte
		want, enc  string
	}{
		{"utf-8", "en", []byte("héllo 字"), "héllo 字", ""},
		{"bom", "en", []byte("\xEF\xBB\xBFhello"), "hello", ""},
		{"utf-16", "en", []byte{0xFF, 0xFE, 'h', 0, 'i', 0}, "hi", ""},
		{"western", "en", []byte("caf\xE9"), "café", "Windows-1252"},
		{"chinese", "zh-Hans", []byte{0xD6, 0xD0, 0xCE, 0xC4}, "中文", "GB18030"},
		{"traditional Chinese", "zh-TW", []byte{0xA4, 0xA4, 0xA4, 0xE5}, "中文", "Big5"},
		{"japanese", "ja", []byte{0x93, 0xFA, 0x96, 0x7B}, "日本", "Shift-JIS"},
	} {
		got, err := Decode(c.b, c.lang, false)
		if err != nil || got.Text != c.want || got.Encoding != c.enc {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
	if _, err := Decode([]byte("a\x00b"), "en", false); !errors.Is(err, ErrBinary) {
		t.Errorf("binary: %v", err)
	}
}

func TestReadCut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("ab字字"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(path, 4, "en")
	if err != nil || got.Text != "ab" || !got.Cut {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err = Read(path, 8, "en"); err != nil || got.Text != "ab字字" || got.Cut {
		t.Errorf("whole: %+v, %v", got, err)
	}
	if _, err := Read(path+"x", 8, "en"); err == nil {
		t.Error("a file that isn't there read")
	}
}

func TestDecodeCutLegacy(t *testing.T) {
	gb, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("中文文本"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(gb[:len(gb)-1], "zh", true)
	if err != nil || got.Encoding != "GB18030" || got.Text != "中文文" {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err = Decode(gb[:len(gb)-1], "zh", false); err == nil && got.Encoding == "GB18030" {
		t.Errorf("a whole file lost its end: %+v", got)
	}
}

func TestParseCSV(t *testing.T) {
	rows, cut := ParseCSV("a,b\n1\n\"x,y\",2,3\n", ',')
	if len(rows) != 3 || len(rows[1]) != 1 || rows[2][0] != "x,y" || cut {
		t.Errorf("%q, %v", rows, cut)
	}
	if rows, _ := ParseCSV("a\tb\n", '\t'); len(rows[0]) != 2 {
		t.Errorf("tabs: %q", rows)
	}
	long := strings.Repeat("x\n", MaxRows+1)
	if rows, cut := ParseCSV(long, ','); len(rows) != MaxRows || !cut {
		t.Errorf("%d rows, cut %v", len(rows), cut)
	}
	var wide []string
	for i := range MaxColumns + 1 {
		wide = append(wide, strconv.Itoa(i))
	}
	if rows, cut := ParseCSV(strings.Join(wide, ","), ','); len(rows[0]) != MaxColumns || !cut {
		t.Errorf("%d columns, cut %v", len(rows[0]), cut)
	}
}

func TestDecodeCutUTF16(t *testing.T) {
	for name, b := range map[string][]byte{
		"an odd byte":             {0xFF, 0xFE, 'a', 0, 'b', 0, 'c'},
		"half a pair":             {0xFF, 0xFE, 'a', 0, 'b', 0, 0x3D, 0xD8},
		"half a pair, big end":    {0xFE, 0xFF, 0, 'a', 0, 'b', 0xD8, 0x3D},
		"a whole pair kept whole": {0xFF, 0xFE, 'a', 0, 'b', 0},
	} {
		got, err := Decode(b, "", true)
		if err != nil || got.Text != "ab" {
			t.Errorf("%s: %q, %v", name, got.Text, err)
		}
	}
}
