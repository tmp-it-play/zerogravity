package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

type diffLine struct {
	Op   byte // '+', '-', ' '
	Text string
}

// maxDiffCells bounds the LCS table; larger edits degrade to a whole-block replace.
const maxDiffCells = 2_000_000

func splitDiffLines(s string) []string {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// lineDiff computes a minimal line-level diff using an LCS table.
func lineDiff(oldText, newText string) []diffLine {
	a, b := splitDiffLines(oldText), splitDiffLines(newText)
	var out []diffLine
	if len(a)*len(b) > maxDiffCells {
		for _, l := range a {
			out = append(out, diffLine{'-', l})
		}
		for _, l := range b {
			out = append(out, diffLine{'+', l})
		}
		return out
	}
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, diffLine{' ', a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, diffLine{'-', a[i]})
			i++
		default:
			out = append(out, diffLine{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, diffLine{'-', a[i]})
	}
	for ; j < m; j++ {
		out = append(out, diffLine{'+', b[j]})
	}
	return out
}

const (
	diffContext       = 2
	diffCollapsedRows = 12
)

// renderDiffBand renders a diff as full-width colored rows. Unchanged runs are
// folded to diffContext lines around each change; collapsed bands cap the row count.
func renderDiffBand(d acp.ContentBlock, width int, expanded bool, s Styles) string {
	lines := lineDiff(d.OldText, d.NewText)
	adds, dels := 0, 0
	for _, l := range lines {
		switch l.Op {
		case '+':
			adds++
		case '-':
			dels++
		}
	}
	header := s.ToolName.Render(truncateSingleLine(d.Path, max(16, width-20))) + " " +
		s.ToolOK.Render(fmt.Sprintf("+%d", adds)) + " " + s.ToolErr.Render(fmt.Sprintf("-%d", dels))

	near := make([]bool, len(lines))
	for i, l := range lines {
		if l.Op == ' ' {
			continue
		}
		for k := max(0, i-diffContext); k <= min(len(lines)-1, i+diffContext); k++ {
			near[k] = true
		}
	}

	rows := []string{header}
	body := 0
	hidden := 0
	for i := 0; i < len(lines); i++ {
		if !expanded && body >= diffCollapsedRows {
			hidden += len(lines) - i
			break
		}
		body++
		if !near[i] {
			j := i
			for j < len(lines) && !near[j] {
				j++
			}
			rows = append(rows, s.Label.Render(fmt.Sprintf("  ... %d unchanged", j-i)))
			i = j - 1
			continue
		}
		rows = append(rows, diffRow(lines[i], width, s))
	}
	if hidden > 0 {
		rows = append(rows, s.Label.Render(fmt.Sprintf("  ... %d more lines (Ctrl+O to expand)", hidden)))
	}
	return strings.Join(rows, "\n")
}

func diffRow(l diffLine, width int, s Styles) string {
	text := strings.ReplaceAll(l.Text, "\t", "    ")
	row := ansi.Truncate(string(l.Op)+" "+text, width, "...")
	switch l.Op {
	case '+':
		return s.DiffAdd.Width(width).Render(row)
	case '-':
		return s.DiffDel.Width(width).Render(row)
	}
	return s.DiffCtx.Render(row)
}
