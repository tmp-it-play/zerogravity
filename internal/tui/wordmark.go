package tui

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// blockFont is a 6-pixel-tall wide font rendered with Unicode half-blocks (2 pixel rows
// per terminal row -> 3 terminal rows total), giving balanced ~1:1 square pixel proportions
// instead of vertically stretched 1:2 terminal cells.
var blockFont = map[rune][]string{
	'Z': {
		"#######",
		"....##.",
		"...##..",
		"..##...",
		".##....",
		"#######",
	},
	'E': {
		"######",
		"##....",
		"#####.",
		"##....",
		"##....",
		"######",
	},
	'R': {
		"######.",
		"##...##",
		"######.",
		"##..##.",
		"##...##",
		"##...##",
	},
	'O': {
		".#####.",
		"##...##",
		"##...##",
		"##...##",
		"##...##",
		".#####.",
	},
	'G': {
		".######",
		"##.....",
		"##..###",
		"##...##",
		"##...##",
		".#####.",
	},
	'A': {
		".#####.",
		"##...##",
		"#######",
		"##...##",
		"##...##",
		"##...##",
	},
	'V': {
		"##...##",
		"##...##",
		"##...##",
		".##.##.",
		".##.##.",
		"..###..",
	},
	'I': {
		"####",
		".##.",
		".##.",
		".##.",
		".##.",
		"####",
	},
	'T': {
		"######",
		"..##..",
		"..##..",
		"..##..",
		"..##..",
		"..##..",
	},
	'Y': {
		"##..##",
		"##..##",
		".####.",
		"..##..",
		"..##..",
		"..##..",
	},
}

const (
	wordmarkFull    = "ZEROGRAVITY"
	wordmarkShort   = "ZGY"
	wordmarkFullMin = 84
	pixelChar       = "█"
	upperHalfChar   = "▀"
	lowerHalfChar   = "▄"
)

// wordmarkGrid lays out text as a 6-row boolean pixel grid with a 1-column gap between glyphs.
func wordmarkGrid(text string) [][]bool {
	rows := make([][]bool, 6)
	for i, r := range text {
		if i > 0 {
			for y := range rows {
				rows[y] = append(rows[y], false)
			}
		}
		for y, line := range blockFont[r] {
			for _, ch := range line {
				rows[y] = append(rows[y], ch == '#')
			}
		}
	}
	return rows
}

// renderWordmark draws text using half-blocks (3 terminal rows tall) with a smooth
// per-column horizontal RGB gradient across the wordmark width.
func renderWordmark(text string, t Theme) string {
	grid := wordmarkGrid(text)
	if len(grid) == 0 || len(grid[0]) == 0 {
		return ""
	}
	w := len(grid[0])
	colStyles := make([]lipgloss.Style, w)
	for x := range colStyles {
		colStyles[x] = lipgloss.NewStyle().Foreground(gradientAt(t.Gradient, float64(x)/float64(max(1, w-1))))
	}

	termRows := (len(grid) + 1) / 2
	lines := make([]string, termRows)
	for ry := 0; ry < termRows; ry++ {
		topRow := grid[ry*2]
		var botRow []bool
		if ry*2+1 < len(grid) {
			botRow = grid[ry*2+1]
		}
		var b strings.Builder
		for x := 0; x < w; x++ {
			top := topRow[x]
			bot := botRow != nil && botRow[x]
			switch {
			case top && bot:
				b.WriteString(colStyles[x].Render(pixelChar))
			case top:
				b.WriteString(colStyles[x].Render(upperHalfChar))
			case bot:
				b.WriteString(colStyles[x].Render(lowerHalfChar))
			default:
				b.WriteByte(' ')
			}
		}
		lines[ry] = strings.TrimRight(b.String(), " ")
	}
	return strings.Join(lines, "\n")
}

// wordmarkFor picks ZEROGRAVITY or ZGY for the available width; "" when even ZGY does not fit.
func wordmarkFor(width int) string {
	switch {
	case width >= wordmarkFullMin && wordmarkWidth(wordmarkFull) <= width:
		return wordmarkFull
	case wordmarkWidth(wordmarkShort) <= width:
		return wordmarkShort
	}
	return ""
}

func wordmarkWidth(text string) int { return len(wordmarkGrid(text)[0]) }

// gradientAt linearly interpolates RGB across evenly spaced stops, t in [0,1].
func gradientAt(stops []color.Color, t float64) color.Color {
	switch len(stops) {
	case 0:
		return lipgloss.NoColor{}
	case 1:
		return stops[0]
	}
	t = min(1, max(0, t))
	seg := t * float64(len(stops)-1)
	i := min(int(seg), len(stops)-2)
	f := seg - float64(i)
	r1, g1, b1 := rgb8(stops[i])
	r2, g2, b2 := rgb8(stops[i+1])
	lerp := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*f + 0.5) }
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", lerp(r1, r2), lerp(g1, g2), lerp(b1, b2)))
}

func rgb8(c color.Color) (uint8, uint8, uint8) {
	r, g, b, _ := c.RGBA()
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)
}
