package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	introTableTag      = "<table"
	introTableEnd      = "</table>"
	introColumnPadding = dip6
)

type introTable struct {
	columns int
	cells   [][]introPiece
}

type introRendering struct {
	text   string
	tables [][]string
}

// A standalone HTML grid can contain images and paragraphs in a single
// cell. Keep those cells separate from the surrounding Markdown stream.
func (d *introDocument) htmlTable(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) < len(introTableTag) || !strings.EqualFold(raw[:len(introTableTag)], introTableTag) || !strings.HasSuffix(strings.ToLower(raw), introTableEnd) {
		return false
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{Type: html.ElementNode, DataAtom: atom.Body, Data: atom.Body.String()})
	if err != nil || len(nodes) != singleItem || nodes[firstIndex].DataAtom != atom.Table {
		return false
	}
	var cells []*html.Node
	var columns int
	for node := range nodes[firstIndex].Descendants() {
		switch node.DataAtom {
		case atom.Table:
			return false
		case atom.Tr:
			start := len(cells)
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.DataAtom == atom.Td || child.DataAtom == atom.Th {
					cells = append(cells, child)
				}
			}
			width := len(cells) - start
			if width == emptyCount || columns != emptyCount && columns != width {
				return false
			}
			columns = width
		}
	}
	if columns == emptyCount {
		return false
	}
	table := introTable{columns: columns}
	// Use the regular token filter, language discovery and gallery. Only
	// the output pieces are local to a cell.
	outer := d.pieces
	for _, cell := range cells {
		var body strings.Builder
		for child := cell.FirstChild; child != nil; child = child.NextSibling {
			html.Render(&body, child)
		}
		d.pieces = nil
		for _, attr := range cell.Attr {
			if attr.Key == introAlign && strings.EqualFold(attr.Val, introCenter) {
				d.centered, d.startCenter = true, true
			}
		}
		d.html(strings.TrimSpace(body.String()), true)
		table.cells = append(table.cells, d.pieces)
		d.centered, d.startCenter = false, false
	}
	d.pieces = outer
	d.raw(fmt.Sprintf(introImageFormat, introTablePrefix, len(d.tables)))
	d.tables = append(d.tables, table)
	return true
}

func (d *introDocument) render(results readme.Translation) *introRendering {
	out := &introRendering{text: renderIntroPieces(d.pieces, results)}
	for _, table := range d.tables {
		cells := make([]string, len(table.cells))
		for i, cell := range table.cells {
			cells[i] = renderIntroPieces(cell, results)
		}
		out.tables = append(out.tables, cells)
	}
	return out
}

func (table introTable) view(content func() []string, options *markdown.Options) {
	ui.Column().Role(ui.RoleTable).Style(s.Width(s.Fill)).Children(func() {
		for first := firstIndex; first < len(table.cells); first += table.columns {
			ui.Row().Role(ui.RoleRow).Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
				for i := first; i < first+table.columns; i++ {
					ui.Column().Role(ui.RoleCell).Style(flexible, s.MinWidth(dip0), s.Overflow(s.Clip), hairline, s.Padding(dip8)).Children(func() {
						markdown.View(func() string { return content()[i] }, options).Style(s.Width(s.Fill), bodyStyle)
					})
				}
			})
		}
	})
}

// MyGo sizes each column by its longest cell. Give each table its own
// width budget so wrapping adapts to the reading column, including on resize.
func introPipeTable(doc *parser.Document, i int, options func() *markdown.Options) {
	block := doc.Block(i)
	columns := len(block.Align)
	source := doc.Source()[block.Start:block.End]
	box := ui.Column().Style(s.Width(s.Fill))
	size := box.Size()
	box.Children(func() {
		ui.DynamicOn(func() float32 { return size.Get().Width }, func(width float32) {
			if width <= dip0 {
				return
			}
			opt := options()
			constraints := &markdown.Theme{FontSize: bodyFontSize}
			constraints.TableCellPadding[firstIndex] = introColumnPadding / bodyFontSize
			constraints.TableMaxColumn = max(float32(dip1), (width/float32(columns)-dip2*introColumnPadding-dip2)/bodyFontSize)
			opt.Theme = constraints
			markdown.View(source, opt).Style(s.Width(s.Fill), bodyStyle)
		})
	})
}
