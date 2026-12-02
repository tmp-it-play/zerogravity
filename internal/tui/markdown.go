package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

var (
	mdHeadingRe = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	mdListRe    = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
	mdBoldRe    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdRuleRe    = regexp.MustCompile(`^\s*([-*_])(\s*[-*_]){2,}\s*$`)
)

// renderMarkdown styles the common Markdown subset agents emit (headings, lists,
// quotes, fenced code, inline code, bold) and wraps it to width with CJK-aware widths.
func renderMarkdown(text string, width int, s Styles) string {
	if width < 8 {
		width = 8
	}
	var out []string
	inFence := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			if lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```")); inFence && lang != "" {
				out = append(out, s.MdCodeGutter.Render("┌ ")+s.Label.Render(lang))
			}
			continue
		}
		if inFence {
			gutter := s.MdCodeGutter.Render("│ ")
			for _, part := range strings.Split(ansi.Hardwrap(line, max(4, width-2), true), "\n") {
				out = append(out, gutter+s.MdCode.Render(part))
			}
			continue
		}
		switch {
		case trimmed == "":
			out = append(out, "")
		case mdRuleRe.MatchString(line):
			out = append(out, s.Divider.Render(strings.Repeat("─", min(width, 40))))
		case mdHeadingRe.MatchString(trimmed):
			h := mdHeadingRe.FindStringSubmatch(trimmed)[1]
			out = append(out, wrapText(s.MdHeading.Render(stripInlineMarks(h)), width))
		case strings.HasPrefix(trimmed, ">"):
			body := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			out = append(out, indentAfterFirstLine(s.MdCodeGutter.Render("│ "), s.MdQuote.Render(wrapText(body, width-2))))
		case mdListRe.MatchString(line):
			m := mdListRe.FindStringSubmatch(line)
			bullet := m[2]
			if !strings.ContainsAny(bullet, "0123456789") {
				bullet = "-"
			}
			prefix := m[1] + s.Label.Render(bullet) + " "
			out = append(out, indentAfterFirstLine(prefix, wrapText(renderInline(m[3], s), width-ansi.StringWidth(prefix))))
		default:
			out = append(out, wrapText(renderInline(line, s), width))
		}
	}
	return strings.Join(out, "\n")
}

// renderInline styles `code` spans and **bold** runs. An unclosed backtick is kept literally.
func renderInline(line string, s Styles) string {
	parts := strings.Split(line, "`")
	if len(parts)%2 == 0 {
		return mdBoldRe.ReplaceAllStringFunc(line, func(m string) string { return s.MdBold.Render(m[2 : len(m)-2]) })
	}
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 {
			b.WriteString(s.MdCode.Render(p))
			continue
		}
		b.WriteString(mdBoldRe.ReplaceAllStringFunc(p, func(m string) string { return s.MdBold.Render(m[2 : len(m)-2]) }))
	}
	return b.String()
}

func stripInlineMarks(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "**", ""), "`", "")
}
