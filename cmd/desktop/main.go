//go:build !android

package main

import (
	"context"
	"embed"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/ui"
	"github.com/lifei6671/github-downloader/locales"
)

// The license keeps the pattern valid in development builds without a ZIP.
//
//go:embed registry-snapshot.*
var desktopMarket embed.FS

const (
	portableCacheDir = "cache"
	privateDirMode   = 0700
)

// MyGo keeps updater and window state separately from the app database.
// Unlike its default paths, SetPath overrides are not created on first use.
func setPortablePaths(desktop *mygo.Application, dir, logs string) error {
	cache := filepath.Join(dir, portableCacheDir)
	desktop.SetPath(mygo.PathUserData, dir)
	desktop.SetPath(mygo.PathCache, cache)
	desktop.SetPath(mygo.PathLogs, logs)
	for _, folder := range []string{cache, logs} {
		if err := os.MkdirAll(folder, privateDirMode); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	// Hand off a second launch before opening the shared download database.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	a, err := app.Open(context.Background(), emptyString, false)
	if err == nil && a.PortableDirectory() != emptyString {
		if err = setPortablePaths(mygo.App, a.PortableDirectory(), a.LogDirectory()); err != nil {
			err = errors.Join(err, a.Close())
		}
	}
	if err != nil {
		mygo.App.WhenReady(func() {
			mygo.Dialog.Error(locales.T(languageChinese, fieldError), locales.T(languageChinese, keyStartupFailed))
			mygo.App.Quit()
		})
		if runErr := mygo.App.Run(); runErr != nil {
			log.Printf(startupErrorFormat, runErr)
		}
		return
	}
	a.SetMarketSeed(desktopMarket)
	a.EnableAccount(context.Background())
	err = ui.Run(a)
	closeErr := a.Close()
	if err != nil {
		log.Printf(desktopErrorFormat, err)
	}
	if closeErr != nil {
		log.Printf(shutdownErrorFormat, closeErr)
	}
}

const (
	desktopErrorFormat  = "desktop: %T"
	shutdownErrorFormat = "shutdown: %T"
	startupErrorFormat  = "startup: %T"
)
