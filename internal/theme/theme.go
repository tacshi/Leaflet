package theme

import (
	"embed"
	"log"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"

	"leaflet/internal/theme/icons"
)

//go:embed fonts/*.ttf
var fonts embed.FS

const (
	UIFont   = "Figtree"
	PageFont = "Source Serif 4"
)

type Palette struct {
	Ground, Sidebar, Surface, Panel                   ui.Color
	Border, Divider, Separator                        ui.Color
	Text, TextSecondary, TextMuted, Placeholder, Icon ui.Color
	Accent, OnAccent, AccentSoft, AccentSoftBorder    ui.Color
	AccentText, NavSelected, AgentSection, Selection  ui.Color
	WarnBg, WarnBorder, WarnText                      ui.Color
	OkBg, OkBorder, OkText                            ui.Color
	DangerBg, DangerBorder, Danger, DangerText        ui.Color
	ChartMuted, Inverse, OnInverse, Hover             ui.Color
	Shadow                                            ui.Color
	Code                                              ui.Color
	Dark, Opaque                                      bool
}

var light = Palette{
	Ground: ui.Hex("#F5F6F8"), Sidebar: ui.Hex("#EDEFF3"), Surface: ui.Hex("#FFFFFF"), Panel: ui.Hex("#FAFAFB"),
	Border: ui.Hex("#DDE0E6"), Divider: ui.Hex("#E6E8EC"),
	Text: ui.Hex("#16181D"), TextSecondary: ui.Hex("#3D424C"), TextMuted: ui.Hex("#565C67"), Placeholder: ui.Hex("#6B717C"), Icon: ui.Hex("#4A505B"),
	Accent: ui.Hex("#3446C9"), OnAccent: ui.Hex("#FFFFFF"), AccentSoft: ui.Hex("#ECEEFC"), AccentSoftBorder: ui.Hex("#C9D0F3"),
	AccentText: ui.Hex("#2A3699"), NavSelected: ui.Hex("#DFE3F6"), AgentSection: ui.Hex("#F1F3FE"), Selection: ui.Hex("#D9DEF8"),
	WarnBg: ui.Hex("#FDF3E7"), WarnBorder: ui.Hex("#F3DDC2"), WarnText: ui.Hex("#7A3A08"),
	OkBg: ui.Hex("#F1F8F3"), OkBorder: ui.Hex("#D5E5DA"), OkText: ui.Hex("#1E5A35"),
	DangerBg: ui.Hex("#FFF7F7"), DangerBorder: ui.Hex("#F0C9C9"), Danger: ui.Hex("#C62828"), DangerText: ui.Hex("#A61B1B"),
	ChartMuted: ui.Hex("#9AA1AD"), Inverse: ui.Hex("#16181D"), OnInverse: ui.Hex("#FFFFFF"),
	Hover: ui.RGBA(22, 24, 29, 0.05), Shadow: ui.RGBA(16, 18, 22, 0.10), Code: ui.Hex("#F1F2F5"),
	Separator: ui.RGBA(0, 0, 0, 0.09),
}

var dark = Palette{
	Ground: ui.Hex("#101216"), Sidebar: ui.Hex("#16191E"), Surface: ui.Hex("#1B1E24"), Panel: ui.Hex("#181B20"),
	Border: ui.Hex("#2E333C"), Divider: ui.Hex("#272B33"),
	Text: ui.Hex("#E9EBEF"), TextSecondary: ui.Hex("#C0C5CE"), TextMuted: ui.Hex("#9EA4AF"), Placeholder: ui.Hex("#8A909B"), Icon: ui.Hex("#A9AFBA"),
	Accent: ui.Hex("#4F5FD9"), OnAccent: ui.Hex("#FFFFFF"), AccentSoft: ui.Hex("#242A4D"), AccentSoftBorder: ui.Hex("#3A4377"),
	AccentText: ui.Hex("#BAC3FF"), NavSelected: ui.Hex("#283058"), AgentSection: ui.Hex("#1E2342"), Selection: ui.Hex("#34407A"),
	WarnBg: ui.Hex("#34261A"), WarnBorder: ui.Hex("#5A4127"), WarnText: ui.Hex("#F2C493"),
	OkBg: ui.Hex("#16291E"), OkBorder: ui.Hex("#29483A"), OkText: ui.Hex("#93D6AA"),
	DangerBg: ui.Hex("#341B1B"), DangerBorder: ui.Hex("#5C2D2D"), Danger: ui.Hex("#E25B5B"), DangerText: ui.Hex("#FFA3A3"),
	ChartMuted: ui.Hex("#6B7280"), Inverse: ui.Hex("#E9EBEF"), OnInverse: ui.Hex("#16181D"),
	Hover: ui.RGBA(233, 235, 239, 0.06), Shadow: ui.RGBA(0, 0, 0, 0.35), Code: ui.Hex("#23272E"),
	Separator: ui.RGBA(255, 255, 255, 0.08), Dark: true,
}

var sepia = Palette{
	Ground: ui.Hex("#F1E8D6"), Sidebar: ui.Hex("#ECE2CD"), Surface: ui.Hex("#F8F1E3"), Panel: ui.Hex("#F4ECDC"),
	Border: ui.Hex("#DCCFB6"), Divider: ui.Hex("#E5D9C3"),
	Text: ui.Hex("#3B2A1A"), TextSecondary: ui.Hex("#5A4632"), TextMuted: ui.Hex("#6B5743"), Placeholder: ui.Hex("#806B55"), Icon: ui.Hex("#67533F"),
	WarnBg: ui.Hex("#F8E8D2"), WarnBorder: ui.Hex("#EBD2B0"), WarnText: ui.Hex("#7A3A08"),
	OkBg: ui.Hex("#EAEEDB"), OkBorder: ui.Hex("#D2DBBC"), OkText: ui.Hex("#2D5A28"),
	DangerBg: ui.Hex("#F8E6DE"), DangerBorder: ui.Hex("#EBC6B8"), Danger: ui.Hex("#B8321F"), DangerText: ui.Hex("#9A2414"),
	ChartMuted: ui.Hex("#A8987F"), Inverse: ui.Hex("#3B2A1A"), OnInverse: ui.Hex("#F8F1E3"),
	Hover: ui.RGBA(59, 42, 26, 0.06), Shadow: ui.RGBA(60, 40, 20, 0.12), Code: ui.Hex("#EFE5D2"),
	Separator: ui.RGBA(80, 50, 20, 0.12), Opaque: true,
}

func init() { sepia = withAccent(sepia, light.Accent) }

var Accents = []struct {
	Name        string
	Light, Dark ui.Color
}{
	{"Indigo", light.Accent, dark.Accent},
	{"Blue", ui.Hex("#1F6FD1"), ui.Hex("#3B82F6")},
	{"Purple", ui.Hex("#7A3FC2"), ui.Hex("#8B5CF6")},
	{"Pink", ui.Hex("#B8256A"), ui.Hex("#D9468A")},
	{"Orange", ui.Hex("#B8500F"), ui.Hex("#D2661F")},
	{"Green", ui.Hex("#1E7A4C"), ui.Hex("#2E8F5E")},
	{"Graphite", ui.Hex("#525866"), ui.Hex("#6E7583")},
}

var (
	lookMu sync.RWMutex
	look   struct {
		sepia  bool
		accent string
	}
)

func Look(isSepia bool, accent string) {
	lookMu.Lock()
	look.sepia, look.accent = isSepia, accent
	lookMu.Unlock()
}

func Accent(name string, isDark bool, system ui.Color) (ui.Color, bool) {
	if name == "system" || name == "" {
		if system.A == 0 {
			name = "Blue"
		} else {
			system.A = 255
			if isDark {
				return system.Mix(ui.Hex("#FFFFFF"), 0.12), true
			}
			return system, true
		}
	}
	for _, a := range Accents[1:] {
		if a.Name == name {
			if isDark {
				return a.Dark, true
			}
			return a.Light, true
		}
	}
	return ui.Color{}, false
}

type paletteKey struct {
	dark, sepia bool
	accent      ui.Color
}

var (
	palettesMu sync.RWMutex
	palettes   = map[paletteKey]*Palette{}
)

func Of(c *ui.Context) *Palette {
	isDark := c.Theme().Dark
	lookMu.RLock()
	accentName, sepia := look.accent, look.sepia
	lookMu.RUnlock()
	accent, _ := Accent(accentName, isDark, c.Preferences().Accent)
	k := paletteKey{isDark, sepia && !isDark, accent}
	palettesMu.RLock()
	p, ok := palettes[k]
	palettesMu.RUnlock()
	if ok {
		return p
	}
	built := made(isDark, k.sepia, accent)
	palettesMu.Lock()
	if existing, ok := palettes[k]; ok {
		palettesMu.Unlock()
		return existing
	}
	palettes[k] = &built
	palettesMu.Unlock()
	return &built
}

func For(isDark bool) *Palette {
	if isDark {
		return &dark
	}
	return &light
}

func PaletteFor(isDark, isSepia bool, accent string) Palette {
	color, _ := Accent(accent, isDark, ui.Color{})
	return made(isDark, isSepia && !isDark, color)
}

func made(isDark, isSepia bool, accent ui.Color) Palette {
	p := *For(isDark)
	if isSepia {
		p = sepia
	}
	if accent.A > 0 {
		p = withAccent(p, accent)
	}
	return p
}

func withAccent(p Palette, accent ui.Color) Palette {
	tint := func(light, dark float32) ui.Color {
		if p.Dark {
			return p.Surface.Mix(accent, dark)
		}
		return p.Surface.Mix(accent, light)
	}
	p.Accent = accent
	p.AccentSoft, p.AccentSoftBorder = tint(0.09, 0.2), tint(0.27, 0.5)
	p.NavSelected, p.AgentSection, p.Selection = tint(0.16, 0.28), tint(0.06, 0.13), tint(0.19, 0.45)
	if p.Dark {
		p.AccentText = accent.Mix(ui.Hex("#FFFFFF"), 0.6)
	} else {
		p.AccentText = accent.Mix(p.Text, 0.25)
	}
	p.OnAccent = ui.Hex("#FFFFFF")
	if 0.299*float32(accent.R)+0.587*float32(accent.G)+0.114*float32(accent.B) > 165 {
		p.OnAccent = ui.Hex("#18181B")
	}
	return p
}

func Apply(c *ui.Context) {
	p := Of(c)
	t := *c.Theme()
	t.Background = p.Surface
	t.Surface = p.Ground
	t.SurfaceHover = p.Hover
	t.SurfacePressed = p.Divider
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.Accent.Mix(p.Text, 0.12)
	t.AccentPressed = p.Accent.Mix(p.Text, 0.22)
	t.AccentText = p.OnAccent
	t.Danger = p.Danger
	t.Selection = p.Selection
	t.Inverse, t.InverseText = p.Inverse, p.OnInverse
	t.Radius = 8
	t.FontSize = 14
	t.Font = UIFont
	c.SetTheme(&t)
}

var (
	pageFontsMu sync.RWMutex
	pageFonts   struct {
		latin, chinese, japanese, code string
		chosen                         int
	}
)

func SetFonts(latin, chinese, japanese, code string) {
	pageFontsMu.Lock()
	pageFonts.latin, pageFonts.chinese, pageFonts.japanese, pageFonts.code = latin, chinese, japanese, code
	pageFonts.chosen++
	pageFontsMu.Unlock()
}

func FontsChosen() int {
	pageFontsMu.RLock()
	defer pageFontsMu.RUnlock()
	return pageFonts.chosen
}

func PageFamily(text string) string {
	pageFontsMu.RLock()
	latin, chinese, japanese := pageFonts.latin, pageFonts.chinese, pageFonts.japanese
	pageFontsMu.RUnlock()
	return familyWith(latin, PageFont, chinese, japanese, text)
}

func CodeFamily(text string) string {
	pageFontsMu.RLock()
	code, chinese, japanese := pageFonts.code, pageFonts.chinese, pageFonts.japanese
	pageFontsMu.RUnlock()
	return familyWith(code, "monospace", chinese, japanese, text)
}

func familyWith(first, fallback, chinese, japanese, text string) string {
	if first == "" {
		first = fallback
	}
	cjk := chinese
	if hasKana(text) {
		cjk = japanese
	}
	if cjk == "" {
		return first
	}
	return first + ", " + cjk
}

func hasKana(text string) bool {
	for _, r := range text {
		if r >= 0x3040 && unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

var registerOnce sync.Once

func RegisterFonts() {
	registerOnce.Do(func() {
		for _, f := range []struct{ file, family string }{
			{"fonts/Figtree.ttf", UIFont},
			{"fonts/Figtree-Italic.ttf", UIFont},
			{"fonts/SourceSerif4.ttf", PageFont},
			{"fonts/SourceSerif4-Italic.ttf", PageFont},
		} {
			data, err := fonts.ReadFile(f.file)
			if err != nil {
				log.Fatal(err)
			}
			if err := ui.RegisterFont(data, f.family); err != nil {
				log.Printf("font %s: %v", f.file, err)
			}
		}
	})
}

var (
	iconMu    sync.Mutex
	iconCache = map[string]*ui.SVG{}
)

func Icon(name string) *ui.SVG {
	iconMu.Lock()
	defer iconMu.Unlock()
	if s, ok := iconCache[name]; ok {
		return s
	}
	data, ok := icons.Read(name)
	if !ok {
		log.Printf("icon %s: not bundled", name)
		data, _ = icons.Read("circle-alert")
	}
	s := ui.MustParseSVG(data)
	iconCache[name] = s
	return s
}

func IconSVG(name string) string { return icons.SVG(name) }
