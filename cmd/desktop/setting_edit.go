package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

// The setter restores a field without scheduling another write, even if
// MyGo defers the watcher until after the current callback.
func watchChange[T comparable](value *ui.Signal[T], change func()) func(T) {
	last := value.Peek()
	ui.Watch(value.Get, func(v, _ T) {
		if v != last {
			last = v
			change()
		}
	})
	return func(v T) {
		last = v
		value.Set(v)
	}
}

// A later change can arrive before the preceding write completes. Only
// the most recent result may reset the controls, including validation errors.
type settingWrites struct {
	pending  int
	rejected bool
}

func (w *settingWrites) start() {
	w.pending++
	w.rejected = false
}

func (w *settingWrites) reject() bool {
	w.rejected = true
	return w.pending == first
}

func (w *settingWrites) finish(ok bool) bool {
	w.pending--
	return w.pending == first && (!ok || w.rejected)
}

type saveOption func(key string, edit func(*app.Preferences, *app.MobileSettings), done func(bool))

// Saves complete in event order. Roll back only once the last edit has
// settled, without treating the restored checkmark as another user edit.
func settingSignal[T comparable](save saveOption, key string, initial T, edit func(*app.Preferences, *app.MobileSettings, T)) *ui.Signal[T] {
	signal := ui.NewSignal(initial)
	saved := initial
	var writes settingWrites
	var restore func(T)
	restore = watchChange(signal, func() {
		value := signal.Get()
		writes.start()
		save(key, func(d *app.Preferences, m *app.MobileSettings) { edit(d, m, value) }, func(ok bool) {
			if ok {
				saved = value
			}
			if writes.finish(ok) {
				restore(saved)
			}
		})
	})
	return signal
}
