package theme

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestApplyFollowsSystemDarkSepiaAndAccent(t *testing.T) {
	t.Cleanup(func() { Look(false, "") })
	Look(false, "Indigo")
	var got *Palette
	tt := ui.NewTester(func() {
		Apply()
		ui.Box().Style(style.Background(C.Surface)).Children(func() {
			ui.Text(func() string {
				got = Of()
				return "ok"
			})
		})
	}, 200, 100)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) != 0 {
			t.Errorf("untracked reads: %v", u)
		}
		if w := tt.OwnedWrites(); len(w) != 0 {
			t.Errorf("owned writes: %v", w)
		}
		if sw := tt.StoreWrites(); len(sw) != 0 {
			t.Errorf("store writes: %v", sw)
		}
		if se := tt.StaticEffects(); len(se) != 0 {
			t.Errorf("static effects: %v", se)
		}
		if dm := tt.DisposedMemos(); len(dm) != 0 {
			t.Errorf("disposed memos: %v", dm)
		}
		tt.Close()
	})
	tt.Frame()
	if got == nil || got.Dark || got.Surface != light.Surface {
		t.Fatalf("initial light palette = %+v", got)
	}

	Look(true, "Green")
	tt.Frame()
	if got.Dark || got.Surface != sepia.Surface || got.Accent != Accents[5].Light {
		t.Fatalf("sepia+green palette = %+v", got)
	}

	tt.SetDark(true)
	tt.Frame()
	if !got.Dark || got.Surface != dark.Surface || got.Accent != Accents[5].Dark {
		t.Fatalf("dark+green palette = %+v", got)
	}

	tt.SetDark(false)
	tt.Frame()
	if got.Dark || got.Surface != sepia.Surface {
		t.Fatalf("back to sepia palette = %+v", got)
	}
}

func TestPageAndCodeFamilies(t *testing.T) {
	t.Cleanup(func() { SetFonts("", "", "", "") })
	cases := []struct {
		name                  string
		latin, zh, ja, code   string
		text, page, codeFonts string
	}{
		{"defaults", "", "", "", "", "日本語の文", PageFont, "monospace"},
		{"latin only", "Helvetica Neue", "", "", "Menlo", "中文", "Helvetica Neue", "Menlo"},
		{"chinese text", "Georgia", "Kaiti SC", "Hiragino Mincho ProN", "", "中文段落 with English",
			"Georgia, Kaiti SC", "monospace, Kaiti SC"},
		{"japanese text", "", "Kaiti SC", "Hiragino Mincho ProN", "Menlo", "漢字とかな",
			PageFont + ", Hiragino Mincho ProN", "Menlo, Hiragino Mincho ProN"},
		{"katakana", "", "Kaiti SC", "Hiragino Mincho ProN", "", "コード", PageFont + ", Hiragino Mincho ProN", "monospace, Hiragino Mincho ProN"},
		{"no chinese font", "", "", "Hiragino Mincho ProN", "", "中文", PageFont, "monospace"},
	}
	for _, tc := range cases {
		SetFonts(tc.latin, tc.zh, tc.ja, tc.code)
		if got := PageFamily(tc.text); got != tc.page {
			t.Errorf("%s: PageFamily = %q, want %q", tc.name, got, tc.page)
		}
		if got := CodeFamily(tc.text); got != tc.codeFonts {
			t.Errorf("%s: CodeFamily = %q, want %q", tc.name, got, tc.codeFonts)
		}
	}
}
