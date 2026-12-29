package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A clickable run leaves press and drag arbitration to the native text
// selection. The enclosing grid's drag source only sees non-text presses.
func selectableTitle(value func() string, open func()) ui.Element {
	return selectableLink(value, open, s.Palette.Text)
}

func selectableLink(value func() string, open func(), ink s.Color) ui.Element {
	if open == nil {
		return ui.Text(value).Selectable()
	}
	return ui.RichText(func() { ui.Text(value).Style(s.TextColor(ink)).OnClick(open) }).Selectable()
}
