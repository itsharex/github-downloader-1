// Package brand exposes the desktop app artwork to the Android UI.
package brand

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

//go:embed app.png
var appPNG []byte

var App = func() *ui.Bitmap {
	bitmap, err := ui.DecodeBitmap(appPNG)
	if err != nil {
		panic(err)
	}
	return bitmap
}()
