package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/backupdav"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// Only this allowlist crosses devices. In particular, Preferences also
// contains local paths, network endpoints, workspace IDs and opt-ins.
type backupPreferences struct {
	Theme, Language                        string
	CompactLibrary, CompactMarket          bool
	AutoTranslateIntro, AutoTranslateNotes bool
	Translator                             network.Translator
	Recommendations                        bool
	MaxActive                              int
	MaxBytesPerSecond                      int64
	AssetOrder                             network.AssetOrder
	AutoCheck, IncludePrereleases          bool
	CheckHours, MetadataDays               int
}

func portablePrefs(p Preferences) backupPreferences {
	return backupPreferences{
		Theme: p.Theme, Language: p.Language, CompactLibrary: p.CompactLibrary, CompactMarket: p.CompactMarket,
		AutoTranslateIntro: p.AutoTranslateIntro, AutoTranslateNotes: p.AutoTranslateNotes, Translator: p.Translator,
		Recommendations: p.Recommendations, MaxActive: p.MaxActive, MaxBytesPerSecond: p.MaxBytesPerSecond, AssetOrder: p.AssetOrder,
		AutoCheck: p.Library.Auto, IncludePrereleases: p.Library.IncludePrereleases, CheckHours: p.Library.CheckHours, MetadataDays: p.Library.MetadataDays,
	}
}

func (b backupPreferences) apply(p Preferences) Preferences {
	p.Theme, p.Language = b.Theme, b.Language
	p.CompactLibrary, p.CompactMarket = b.CompactLibrary, b.CompactMarket
	p.AutoTranslateIntro, p.AutoTranslateNotes, p.Translator = b.AutoTranslateIntro, b.AutoTranslateNotes, b.Translator
	p.Recommendations = b.Recommendations
	p.MaxActive, p.MaxBytesPerSecond, p.AssetOrder = b.MaxActive, b.MaxBytesPerSecond, b.AssetOrder
	p.Library = library.Schedule{Auto: b.AutoCheck, IncludePrereleases: b.IncludePrereleases, CheckHours: b.CheckHours, MetadataDays: b.MetadataDays}
	return p
}

type backupContent struct {
	Order       string
	Library     store.BackupLibrary
	Preferences backupPreferences
}

type backupSnapshot struct {
	DeviceName string
	Created    time.Time
	Content    backupContent
}

type backupProtection string

const (
	BackupExtension                      = ".gtbak"
	backupFormatName                     = "GitTrove"
	backupFormatVersion                  = 1
	backupPlain         backupProtection = "none"
	maxBackupAppearance                  = 64
)

// The outer envelope identifies the codec before reading its payload.
// Unsupported protection modes must never fall back to plaintext.
type backupEnvelope struct {
	Format     string
	Version    int
	Protection backupProtection
	SHA256     string
	Payload    json.RawMessage
}

func (a *App) backupContent(ctx context.Context) (backupContent, error) {
	a.prefs.mu.RLock()
	defer a.prefs.mu.RUnlock()
	lib, err := a.Store.BackupLibrary(ctx)
	if err != nil {
		return backupContent{}, err
	}
	return backupContent{Library: lib, Order: a.backupOrder(), Preferences: portablePrefs(a.prefs.value.Preferences)}, nil
}

func backupDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (b backupContent) digest() (string, error) {
	data, err := json.Marshal(b)
	if err != nil {
		return emptyString, err
	}
	return backupDigest(data), nil
}

func (b backupSnapshot) valid() bool {
	if !library.ValidAppOrder(b.Content.Order) {
		return false
	}
	if !validBackupName(b.DeviceName) || b.Created.IsZero() || !b.Content.Preferences.apply(Defaults()).valid(false) || b.Content.Library.Validate() != nil {
		return false
	}
	for _, c := range b.Content.Library.Categories {
		if !library.ValidCategoryName(c.Name) {
			return false
		}
		for _, v := range []string{c.Icon, c.Color} {
			if len(v) > maxBackupAppearance || strings.ContainsFunc(v, unicode.IsControl) {
				return false
			}
		}
	}
	return true
}

func (b backupSnapshot) encode() ([]byte, error) {
	if !b.valid() {
		return nil, errBackupFormat
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, errBackupFormat
	}
	envelope := backupEnvelope{Format: backupFormatName, Version: backupFormatVersion, Protection: backupPlain, SHA256: backupDigest(raw), Payload: raw}
	data, err := json.Marshal(envelope)
	if err != nil || len(data) > backupdav.MaxSize {
		return nil, errBackupFormat
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > backupdav.MaxSize {
		return nil, errBackupFormat
	}
	return buf.Bytes(), nil
}

func decodeBackup(data []byte) (backupSnapshot, error) {
	var b backupSnapshot
	if len(data) > backupdav.MaxSize {
		return b, errBackupFormat
	}
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return b, errBackupFormat
	}
	raw, err := io.ReadAll(io.LimitReader(reader, backupdav.MaxSize+indexStep))
	closeErr := reader.Close()
	if err != nil || closeErr != nil || len(raw) > backupdav.MaxSize || !utf8.Valid(raw) {
		return b, errBackupFormat
	}
	var e backupEnvelope
	if json.Unmarshal(raw, &e) != nil || e.Format != backupFormatName || e.Version != backupFormatVersion || e.Protection != backupPlain || e.SHA256 != backupDigest(e.Payload) {
		return b, errBackupFormat
	}
	if json.Unmarshal(e.Payload, &b) != nil || !b.valid() {
		return backupSnapshot{}, errBackupFormat
	}
	// V1 has a canonical JSON representation with all fields present.
	// A missing library must not be interpreted as an intentional wipe.
	canonical, err := json.Marshal(b)
	if err != nil || !bytes.Equal(canonical, e.Payload) {
		return backupSnapshot{}, errBackupFormat
	}
	return b, nil
}
