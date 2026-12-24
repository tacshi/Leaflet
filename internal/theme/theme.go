package theme

import (
	"embed"
	"log"
	"sync"
	"unicode"

	"github.com/egoist/mygo/style"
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
	Ground, Sidebar, Surface, Panel                   style.Color
	Border, Divider, Separator                        style.Color
	Text, TextSecondary, TextMuted, Placeholder, Icon style.Color
	Accent, OnAccent, AccentSoft, AccentSoftBorder    style.Color
	AccentText, NavSelected, AgentSection, Selection  style.Color
	WarnBg, WarnBorder, WarnText                      style.Color
	OkBg, OkBorder, OkText                            style.Color
	DangerBg, DangerBorder, Danger, DangerText        style.Color
	ChartMuted, Inverse, OnInverse, Hover             style.Color
	Shadow                                            style.Color
	Code                                              style.Color
	Dark, Opaque                                      bool
}

var light = Palette{
	Ground: style.Hex("#F5F6F8"), Sidebar: style.Hex("#EDEFF3"), Surface: style.Hex("#FFFFFF"), Panel: style.Hex("#FAFAFB"),
	Border: style.Hex("#DDE0E6"), Divider: style.Hex("#E6E8EC"),
	Text: style.Hex("#16181D"), TextSecondary: style.Hex("#3D424C"), TextMuted: style.Hex("#565C67"), Placeholder: style.Hex("#6B717C"), Icon: style.Hex("#4A505B"),
	Accent: style.Hex("#3446C9"), OnAccent: style.Hex("#FFFFFF"), AccentSoft: style.Hex("#ECEEFC"), AccentSoftBorder: style.Hex("#C9D0F3"),
	AccentText: style.Hex("#2A3699"), NavSelected: style.Hex("#DFE3F6"), AgentSection: style.Hex("#F1F3FE"), Selection: style.Hex("#D9DEF8"),
	WarnBg: style.Hex("#FDF3E7"), WarnBorder: style.Hex("#F3DDC2"), WarnText: style.Hex("#7A3A08"),
	OkBg: style.Hex("#F1F8F3"), OkBorder: style.Hex("#D5E5DA"), OkText: style.Hex("#1E5A35"),
	DangerBg: style.Hex("#FFF7F7"), DangerBorder: style.Hex("#F0C9C9"), Danger: style.Hex("#C62828"), DangerText: style.Hex("#A61B1B"),
	ChartMuted: style.Hex("#9AA1AD"), Inverse: style.Hex("#16181D"), OnInverse: style.Hex("#FFFFFF"),
	Hover: style.RGBA(22, 24, 29, 0.05), Shadow: style.RGBA(16, 18, 22, 0.10), Code: style.Hex("#F1F2F5"),
	Separator: style.RGBA(0, 0, 0, 0.09),
}

var dark = Palette{
	Ground: style.Hex("#101216"), Sidebar: style.Hex("#16191E"), Surface: style.Hex("#1B1E24"), Panel: style.Hex("#181B20"),
	Border: style.Hex("#2E333C"), Divider: style.Hex("#272B33"),
	Text: style.Hex("#E9EBEF"), TextSecondary: style.Hex("#C0C5CE"), TextMuted: style.Hex("#9EA4AF"), Placeholder: style.Hex("#8A909B"), Icon: style.Hex("#A9AFBA"),
	Accent: style.Hex("#4F5FD9"), OnAccent: style.Hex("#FFFFFF"), AccentSoft: style.Hex("#242A4D"), AccentSoftBorder: style.Hex("#3A4377"),
	AccentText: style.Hex("#BAC3FF"), NavSelected: style.Hex("#283058"), AgentSection: style.Hex("#1E2342"), Selection: style.Hex("#34407A"),
	WarnBg: style.Hex("#34261A"), WarnBorder: style.Hex("#5A4127"), WarnText: style.Hex("#F2C493"),
	OkBg: style.Hex("#16291E"), OkBorder: style.Hex("#29483A"), OkText: style.Hex("#93D6AA"),
	DangerBg: style.Hex("#341B1B"), DangerBorder: style.Hex("#5C2D2D"), Danger: style.Hex("#E25B5B"), DangerText: style.Hex("#FFA3A3"),
	ChartMuted: style.Hex("#6B7280"), Inverse: style.Hex("#E9EBEF"), OnInverse: style.Hex("#16181D"),
	Hover: style.RGBA(233, 235, 239, 0.06), Shadow: style.RGBA(0, 0, 0, 0.35), Code: style.Hex("#23272E"),
	Separator: style.RGBA(255, 255, 255, 0.08), Dark: true,
}

var sepia = Palette{
	Ground: style.Hex("#F1E8D6"), Sidebar: style.Hex("#ECE2CD"), Surface: style.Hex("#F8F1E3"), Panel: style.Hex("#F4ECDC"),
	Border: style.Hex("#DCCFB6"), Divider: style.Hex("#E5D9C3"),
	Text: style.Hex("#3B2A1A"), TextSecondary: style.Hex("#5A4632"), TextMuted: style.Hex("#6B5743"), Placeholder: style.Hex("#806B55"), Icon: style.Hex("#67533F"),
	WarnBg: style.Hex("#F8E8D2"), WarnBorder: style.Hex("#EBD2B0"), WarnText: style.Hex("#7A3A08"),
	OkBg: style.Hex("#EAEEDB"), OkBorder: style.Hex("#D2DBBC"), OkText: style.Hex("#2D5A28"),
	DangerBg: style.Hex("#F8E6DE"), DangerBorder: style.Hex("#EBC6B8"), Danger: style.Hex("#B8321F"), DangerText: style.Hex("#9A2414"),
	ChartMuted: style.Hex("#A8987F"), Inverse: style.Hex("#3B2A1A"), OnInverse: style.Hex("#F8F1E3"),
	Hover: style.RGBA(59, 42, 26, 0.06), Shadow: style.RGBA(60, 40, 20, 0.12), Code: style.Hex("#EFE5D2"),
	Separator: style.RGBA(80, 50, 20, 0.12), Opaque: true,
}

func init() { sepia = withAccent(sepia, light.Accent) }

var Accents = []struct {
	Name        string
	Light, Dark style.Color
}{
	{"Indigo", light.Accent, dark.Accent},
	{"Blue", style.Hex("#1F6FD1"), style.Hex("#3B82F6")},
	{"Purple", style.Hex("#7A3FC2"), style.Hex("#8B5CF6")},
	{"Pink", style.Hex("#B8256A"), style.Hex("#D9468A")},
	{"Orange", style.Hex("#B8500F"), style.Hex("#D2661F")},
	{"Green", style.Hex("#1E7A4C"), style.Hex("#2E8F5E")},
	{"Graphite", style.Hex("#525866"), style.Hex("#6E7583")},
}

type lookState struct {
	sepia  bool
	accent string
}

var lookSig = ui.NewSignal(lookState{})

func Look(isSepia bool, accent string) {
	lookSig.Set(lookState{sepia: isSepia, accent: accent})
}

func Accent(name string, isDark bool, system style.Color) (style.Color, bool) {
	if name == "system" || name == "" {
		if system.A == 0 {
			name = "Blue"
		} else {
			system.A = 255
			if isDark {
				return system.Mix(style.Hex("#FFFFFF"), 0.12), true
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
	return style.Color{}, false
}

type paletteKey struct {
	dark, sepia bool
	accent      style.Color
}

var (
	palettesMu sync.RWMutex
	palettes   = map[paletteKey]*Palette{}
)

func paletteOf(isDark, isSepia bool, accentName string, system style.Color) *Palette {
	accent, _ := Accent(accentName, isDark, system)
	k := paletteKey{isDark, isSepia && !isDark, accent}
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

func Of() *Palette {
	c := ui.Current()
	isDark := c.Theme().Dark
	lk := lookSig.Get()
	return paletteOf(isDark, lk.sepia, lk.accent, c.Preferences().Accent)
}

// Peek returns the current palette without subscribing to theme or look signals,
// for Draw callbacks and event handlers.
func Peek() *Palette {
	c := ui.Current()
	return ui.Untrack(func() *Palette {
		lk := lookSig.Peek()
		return paletteOf(c.Theme().Dark, lk.sepia, lk.accent, c.Preferences().Accent)
	})
}

// C holds reactive color accessors for every Palette token, usable directly
// in style attributes (e.g. style.Background(theme.C.Surface)).
var C = struct {
	Ground, Sidebar, Surface, Panel                   func() style.Color
	Border, Divider, Separator                        func() style.Color
	Text, TextSecondary, TextMuted, Placeholder, Icon func() style.Color
	Accent, OnAccent, AccentSoft, AccentSoftBorder    func() style.Color
	AccentText, NavSelected, AgentSection, Selection  func() style.Color
	WarnBg, WarnBorder, WarnText                      func() style.Color
	OkBg, OkBorder, OkText                            func() style.Color
	DangerBg, DangerBorder, Danger, DangerText        func() style.Color
	ChartMuted, Inverse, OnInverse, Hover             func() style.Color
	Shadow, Code                                      func() style.Color
}{
	Ground:           func() style.Color { return Of().Ground },
	Sidebar:          func() style.Color { return Of().Sidebar },
	Surface:          func() style.Color { return Of().Surface },
	Panel:            func() style.Color { return Of().Panel },
	Border:           func() style.Color { return Of().Border },
	Divider:          func() style.Color { return Of().Divider },
	Separator:        func() style.Color { return Of().Separator },
	Text:             func() style.Color { return Of().Text },
	TextSecondary:    func() style.Color { return Of().TextSecondary },
	TextMuted:        func() style.Color { return Of().TextMuted },
	Placeholder:      func() style.Color { return Of().Placeholder },
	Icon:             func() style.Color { return Of().Icon },
	Accent:           func() style.Color { return Of().Accent },
	OnAccent:         func() style.Color { return Of().OnAccent },
	AccentSoft:       func() style.Color { return Of().AccentSoft },
	AccentSoftBorder: func() style.Color { return Of().AccentSoftBorder },
	AccentText:       func() style.Color { return Of().AccentText },
	NavSelected:      func() style.Color { return Of().NavSelected },
	AgentSection:     func() style.Color { return Of().AgentSection },
	Selection:        func() style.Color { return Of().Selection },
	WarnBg:           func() style.Color { return Of().WarnBg },
	WarnBorder:       func() style.Color { return Of().WarnBorder },
	WarnText:         func() style.Color { return Of().WarnText },
	OkBg:             func() style.Color { return Of().OkBg },
	OkBorder:         func() style.Color { return Of().OkBorder },
	OkText:           func() style.Color { return Of().OkText },
	DangerBg:         func() style.Color { return Of().DangerBg },
	DangerBorder:     func() style.Color { return Of().DangerBorder },
	Danger:           func() style.Color { return Of().Danger },
	DangerText:       func() style.Color { return Of().DangerText },
	ChartMuted:       func() style.Color { return Of().ChartMuted },
	Inverse:          func() style.Color { return Of().Inverse },
	OnInverse:        func() style.Color { return Of().OnInverse },
	Hover:            func() style.Color { return Of().Hover },
	Shadow:           func() style.Color { return Of().Shadow },
	Code:             func() style.Color { return Of().Code },
}

func For(isDark bool) *Palette {
	if isDark {
		return &dark
	}
	return &light
}

func PaletteFor(isDark, isSepia bool, accent string) Palette {
	color, _ := Accent(accent, isDark, style.Color{})
	return made(isDark, isSepia && !isDark, color)
}

func made(isDark, isSepia bool, accent style.Color) Palette {
	p := *For(isDark)
	if isSepia {
		p = sepia
	}
	if accent.A > 0 {
		p = withAccent(p, accent)
	}
	return p
}

func withAccent(p Palette, accent style.Color) Palette {
	tint := func(light, dark float32) style.Color {
		if p.Dark {
			return p.Surface.Mix(accent, dark)
		}
		return p.Surface.Mix(accent, light)
	}
	p.Accent = accent
	p.AccentSoft, p.AccentSoftBorder = tint(0.09, 0.2), tint(0.27, 0.5)
	p.NavSelected, p.AgentSection, p.Selection = tint(0.16, 0.28), tint(0.06, 0.13), tint(0.19, 0.45)
	if p.Dark {
		p.AccentText = accent.Mix(style.Hex("#FFFFFF"), 0.6)
	} else {
		p.AccentText = accent.Mix(p.Text, 0.25)
	}
	p.OnAccent = style.Hex("#FFFFFF")
	if 0.299*float32(accent.R)+0.587*float32(accent.G)+0.114*float32(accent.B) > 165 {
		p.OnAccent = style.Hex("#18181B")
	}
	return p
}

func buildUITheme(base *ui.Theme, p *Palette) *ui.Theme {
	t := *base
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
	return &t
}

func Apply() {
	c := ui.Current()
	ui.Effect(func() {
		lk := lookSig.Get()
		sysAccent := c.Preferences().Accent
		lightPal := paletteOf(false, lk.sepia, lk.accent, sysAccent)
		darkPal := paletteOf(true, false, lk.accent, sysAccent)
		c.SetThemes(buildUITheme(ui.LightTheme(), lightPal), buildUITheme(ui.DarkTheme(), darkPal))
	})
}

var (
	pageFontsMu    sync.RWMutex
	fontsChosenSig = ui.NewSignal(0)
	pageFonts      struct {
		latin, chinese, japanese, code string
		chosen                         int
	}
)

func SetFonts(latin, chinese, japanese, code string) {
	pageFontsMu.Lock()
	pageFonts.latin, pageFonts.chinese, pageFonts.japanese, pageFonts.code = latin, chinese, japanese, code
	pageFonts.chosen++
	chosen := pageFonts.chosen
	pageFontsMu.Unlock()
	fontsChosenSig.Set(chosen)
}

func FontsChosen() int {
	return fontsChosenSig.Get()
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
