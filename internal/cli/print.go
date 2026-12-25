package cli

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"text/tabwriter"
	"unicode/utf8"

	"github.com/fatih/color"
)

// Glyphs from the brand guide: every state has a shape as well as a word.
var glyphs = map[string]string{"up": "●", "late": "◐", "down": "◆", "paused": "‖", "new": "◌"}

var stateColors = map[string]*color.Color{
	"up":     rgb(0x5F, 0xC4, 0x7A),
	"late":   rgb(0xE8, 0x96, 0x3C),
	"down":   rgb(0xF0, 0x64, 0x5A),
	"paused": rgb(0x8A, 0x99, 0x9C),
	"new":    rgb(0x8A, 0x99, 0x9C),
}

// rgb is a colour that is written whenever it is used: the Printer knows
// whether to colour, and fatih/color's own guess from os.Stdout would
// undo --color always in a pipe.
func rgb(r, g, b int) *color.Color {
	c := color.RGB(r, g, b)
	c.EnableColor()
	return c
}

// Printer writes tables, with colour only when asked.
type Printer struct {
	Out   io.Writer
	Color bool
}

// State renders a state with its glyph, coloured when enabled.
func (p *Printer) State(s string) string {
	g, ok := glyphs[s]
	if !ok {
		g = "?"
	}
	text := g + " " + s
	if p.Color {
		if c, ok := stateColors[s]; ok {
			return c.Sprint(text)
		}
	}
	return text
}

// Glyph renders a state's glyph alone, coloured when enabled.
func (p *Printer) Glyph(s string) string {
	g, ok := glyphs[s]
	if !ok {
		g = "?"
	}
	if c, ok := stateColors[s]; ok && p.Color {
		return c.Sprint(g)
	}
	return g
}

// colorCodes are the sequences that take no room on the screen.
var colorCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// visible is how many columns s takes, colour codes left out.
func visible(s string) int {
	return utf8.RuneCountInString(colorCodes.ReplaceAllString(s, ""))
}

// Table prints aligned columns, two spaces apart. A cell may be coloured.
func (p *Printer) Table(header []string, rows [][]string) {
	if len(header) > 0 {
		rows = append([][]string{header}, rows...)
	}
	var widths []int
	for _, r := range rows {
		for i, cell := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], visible(cell))
		}
	}
	for _, r := range rows {
		var line strings.Builder
		for i, cell := range r {
			line.WriteString(cell)
			if i < len(r)-1 {
				line.WriteString(strings.Repeat(" ", widths[i]-visible(cell)+2))
			}
		}
		fmt.Fprintln(p.Out, line.String())
	}
}

// KV prints aligned key-value lines.
func (p *Printer) KV(pairs [][2]string) {
	tw := tabwriter.NewWriter(p.Out, 0, 4, 2, ' ', 0)
	for _, kv := range pairs {
		fmt.Fprintf(tw, "%s\t%s\n", kv[0], kv[1])
	}
	_ = tw.Flush()
}

// JSON writes the raw API payload unchanged, with a trailing newline.
func (p *Printer) JSON(raw []byte) {
	_, _ = p.Out.Write(raw)
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		_, _ = io.WriteString(p.Out, "\n")
	}
}
