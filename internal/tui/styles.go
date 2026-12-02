package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme is one light- or dark-background variant of a zgy palette. Body text uses
// the terminal's own foreground and nothing paints a background except diff bands,
// so every theme sits naturally on the terminal background.
type Theme struct {
	Name   string
	Dark   bool
	Text   color.Color
	Subtle color.Color
	Muted  color.Color
	Border color.Color
	Accent color.Color
	// Info is the secondary accent (cyan family in the default palette).
	Info  color.Color
	OK    color.Color
	Warn  color.Color
	Err   color.Color
	Code  color.Color
	AddFg color.Color
	AddBg color.Color
	DelFg color.Color
	DelBg color.Color
	// Gradient stops (left to right) and drop shadow for the launch wordmark.
	Gradient []color.Color
	Shadow   color.Color
}

// Palette pairs the variants; the model picks one from the detected background.
type Palette struct {
	Light Theme
	Dark  Theme
}

const DefaultThemeName = "orbital"

// ThemeNames lists built-in themes in picker order.
var ThemeNames = []string{"orbital", "violet", "teal", "mono"}

// themeAliases keeps names saved by older zgy versions working.
var themeAliases = map[string]string{"auto": "orbital", "paper": "orbital", "ink": "orbital", "ember": "orbital"}

func hexes(hs ...string) []color.Color {
	out := make([]color.Color, len(hs))
	for i, h := range hs {
		out[i] = lipgloss.Color(h)
	}
	return out
}

// Neutral slate (light) and charcoal/silver (dark) bases shared by every palette.
func baseLight() Theme {
	c := lipgloss.Color
	return Theme{
		Text: lipgloss.NoColor{}, Subtle: c("#475569"), Muted: c("#64748B"), Border: c("#CBD5E1"),
		OK: c("#15803D"), Warn: c("#B45309"), Err: c("#B91C1C"),
		AddFg: c("#14532D"), AddBg: c("#DCFCE7"), DelFg: c("#7F1D1D"), DelBg: c("#FEE2E2"),
		Shadow: c("#CBD5E1"),
	}
}

func baseDark() Theme {
	c := lipgloss.Color
	return Theme{
		Dark: true, Text: lipgloss.NoColor{}, Subtle: c("#A1A1AA"), Muted: c("#71717A"), Border: c("#3F3F46"),
		OK: c("#4ADE80"), Warn: c("#FBBF24"), Err: c("#F87171"),
		AddFg: c("#BBF7D0"), AddBg: c("#14321F"), DelFg: c("#FECACA"), DelBg: c("#3F1418"),
		Shadow: c("#3B4252"),
	}
}

func variant(base Theme, name, accent, info, code string, gradient ...string) Theme {
	base.Name = name
	base.Accent, base.Info, base.Code = lipgloss.Color(accent), lipgloss.Color(info), lipgloss.Color(code)
	base.Gradient = hexes(gradient...)
	return base
}

var Themes = map[string]Palette{
	"orbital": {
		Light: variant(baseLight(), "orbital", "#5B4CE6", "#0E7490", "#0369A1", "#6D28D9", "#4F46E5", "#2563EB", "#0D9488"),
		Dark:  variant(baseDark(), "orbital", "#8B7BFF", "#38BDF8", "#7DD3FC", "#A78BFA", "#818CF8", "#60A5FA", "#2DD4BF"),
	},
	"violet": {
		Light: variant(baseLight(), "violet", "#7C3AED", "#0E7490", "#6D28D9", "#5B21B6", "#7C3AED", "#9333EA"),
		Dark:  variant(baseDark(), "violet", "#A78BFA", "#38BDF8", "#C4B5FD", "#C4B5FD", "#A78BFA", "#8B5CF6"),
	},
	"teal": {
		Light: variant(baseLight(), "teal", "#0F766E", "#0369A1", "#0E7490", "#115E59", "#0F766E", "#0891B2"),
		Dark:  variant(baseDark(), "teal", "#2DD4BF", "#38BDF8", "#5EEAD4", "#5EEAD4", "#2DD4BF", "#22D3EE"),
	},
	"mono": {
		Light: variant(baseLight(), "mono", "#27272A", "#52525B", "#3F3F46", "#18181B", "#52525B", "#A1A1AA"),
		Dark:  variant(baseDark(), "mono", "#F4F4F5", "#A1A1AA", "#D4D4D8", "#FAFAFA", "#A1A1AA", "#52525B"),
	},
}

// LookupTheme returns the named theme's variant for the background, falling back to orbital.
func LookupTheme(name string, dark bool) (Theme, bool) {
	if alias, ok := themeAliases[name]; ok {
		name = alias
	}
	p, ok := Themes[name]
	if !ok {
		p = Themes[DefaultThemeName]
	}
	if dark {
		return p.Dark, ok
	}
	return p.Light, ok
}

type Styles struct {
	Theme         Theme
	Brand         lipgloss.Style
	PathText      lipgloss.Style
	BranchBadge   lipgloss.Style
	ModelBadge    lipgloss.Style
	ModeDefault   lipgloss.Style
	ModeAuto      lipgloss.Style
	ModePlan      lipgloss.Style
	ModeAccept    lipgloss.Style
	StatusIdle    lipgloss.Style
	StatusBusy    lipgloss.Style
	StatusError   lipgloss.Style
	Label         lipgloss.Style
	Divider       lipgloss.Style
	WelcomeBox    lipgloss.Style
	WelcomeTitle  lipgloss.Style
	Text          lipgloss.Style
	UserBlock     lipgloss.Style
	UserMarker    lipgloss.Style
	AssistantMark lipgloss.Style
	ThinkHeader   lipgloss.Style
	ThinkBody     lipgloss.Style
	ToolBox       lipgloss.Style
	ToolRun       lipgloss.Style
	ToolOK        lipgloss.Style
	ToolErr       lipgloss.Style
	ToolPending   lipgloss.Style
	ToolName      lipgloss.Style
	ToolMeta      lipgloss.Style
	ToolOutput    lipgloss.Style
	TurnFooter    lipgloss.Style
	SystemNotice  lipgloss.Style
	ErrorNotice   lipgloss.Style
	InputBox      lipgloss.Style
	InputBoxBusy  lipgloss.Style
	ModalBox      lipgloss.Style
	PermBox       lipgloss.Style
	ModalTitle    lipgloss.Style
	ModalItem     lipgloss.Style
	ModalSelected lipgloss.Style
	HintBar       lipgloss.Style
	DiffAdd       lipgloss.Style
	DiffDel       lipgloss.Style
	DiffCtx       lipgloss.Style
	MdHeading     lipgloss.Style
	MdBold        lipgloss.Style
	MdCode        lipgloss.Style
	MdCodeGutter  lipgloss.Style
	MdQuote       lipgloss.Style
}

func DefaultStyles() Styles { return NewStyles(Themes[DefaultThemeName].Light) }

func NewStyles(t Theme) Styles {
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	leftBar := func(c color.Color) lipgloss.Style {
		return lipgloss.NewStyle().
			Border(lipgloss.Border{Left: "│"}, false, false, false, true).
			BorderForeground(c).
			PaddingLeft(1)
	}
	box := func(c color.Color) lipgloss.Style {
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(c).Padding(0, 1)
	}

	return Styles{
		Theme:         t,
		Brand:         fg(t.Accent).Bold(true),
		PathText:      fg(t.Text),
		BranchBadge:   fg(t.Info),
		ModelBadge:    fg(t.Info).Bold(true),
		ModeDefault:   fg(t.Subtle),
		ModeAuto:      fg(t.OK).Bold(true),
		ModePlan:      fg(t.Warn).Bold(true),
		ModeAccept:    fg(t.Accent).Bold(true),
		StatusIdle:    fg(t.OK).Bold(true),
		StatusBusy:    fg(t.Warn).Bold(true),
		StatusError:   fg(t.Err).Bold(true),
		Label:         fg(t.Muted),
		Divider:       fg(t.Border),
		WelcomeBox:    box(t.Border).Padding(1, 2),
		WelcomeTitle:  fg(t.Accent).Bold(true),
		Text:          fg(t.Text),
		UserBlock:     leftBar(t.Accent).Foreground(t.Text),
		UserMarker:    fg(t.Accent).Bold(true),
		AssistantMark: fg(t.Info).Bold(true),
		ThinkHeader:   fg(t.Muted).Italic(true),
		ThinkBody:     leftBar(t.Border).Foreground(t.Subtle).Italic(true),
		ToolBox:       leftBar(t.Border),
		ToolRun:       fg(t.Info).Bold(true),
		ToolOK:        fg(t.OK).Bold(true),
		ToolErr:       fg(t.Err).Bold(true),
		ToolPending:   fg(t.Warn).Bold(true),
		ToolName:      fg(t.Text).Bold(true),
		ToolMeta:      fg(t.Muted),
		ToolOutput:    fg(t.Subtle),
		TurnFooter:    fg(t.Muted),
		SystemNotice:  leftBar(t.Info).Foreground(t.Subtle),
		ErrorNotice:   leftBar(t.Err).Foreground(t.Err),
		InputBox:      box(t.Accent),
		InputBoxBusy:  box(t.Warn),
		ModalBox:      box(t.Info),
		PermBox:       box(t.Warn),
		ModalTitle:    fg(t.Warn).Bold(true),
		ModalItem:     fg(t.Text),
		ModalSelected: fg(t.Accent).Bold(true),
		HintBar:       fg(t.Muted).Padding(0, 1),
		DiffAdd:       lipgloss.NewStyle().Foreground(t.AddFg).Background(t.AddBg),
		DiffDel:       lipgloss.NewStyle().Foreground(t.DelFg).Background(t.DelBg),
		DiffCtx:       fg(t.Subtle),
		MdHeading:     fg(t.Accent).Bold(true),
		MdBold:        fg(t.Text).Bold(true),
		MdCode:        fg(t.Code),
		MdCodeGutter:  fg(t.Border),
		MdQuote:       fg(t.Subtle).Italic(true),
	}
}

func (s Styles) ModeStyle(modeID string) lipgloss.Style {
	switch modeID {
	case "auto":
		return s.ModeAuto
	case "plan":
		return s.ModePlan
	case "accept-edits":
		return s.ModeAccept
	default:
		return s.ModeDefault
	}
}
