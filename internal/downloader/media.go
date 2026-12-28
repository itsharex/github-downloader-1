package downloader

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

// Only the platform bridge handles content URIs. The Go engine owns all
// descriptors returned by OpenRead/OpenWrite, including on cancellation.
type MediaAction string

const (
	MediaFind         MediaAction = "find"
	MediaInsert       MediaAction = "insert"
	MediaRead         MediaAction = "read"
	MediaWrite        MediaAction = "write"
	MediaRename       MediaAction = "rename"
	MediaRelease      MediaAction = "release"
	MediaShare        MediaAction = "share"
	MediaDelete       MediaAction = "delete"
	StateUnknown                  = "SaveUnknown"
	mediaVolume                   = "external_primary"
	mediaFolder                   = "Download/GitTrove/"
	mediaSep                      = "/"
	mediaUnclear                  = "media_result_uncertain"
	ReasonPrivateCopy             = "private_copy_invalid"
	mediaBusy                     = "publication in progress"
	mediaTrace                    = "M0.3 task=%s op=%s bytes=%d ms=%d"
	mediaCommit                   = "M0.3 task=%s state=%s history=%t cleanup=%t"
	mediaLeft                     = " ("
	mediaRight                    = ")"
	mediaPrefix                   = "GitTrove-"
	ReasonSpace                   = "media_out_of_space"
)

var (
	ErrMediaUnclear = errors.New(mediaUnclear)
	ErrPrivateCopy  = errors.New(ReasonPrivateCopy)
	ErrPublishing   = errors.New(mediaBusy)
)

type Publication struct {
	Automatic                           bool `json:",omitempty"`
	TargetOS, TargetArch, TargetVariant string
	Volume, Folder, OriginalName        string
	Token, URI, Name, Replaces          string
	Expires                             int64
	Renaming, Intent, Review, Cleanup   bool
	Ended                               time.Time
}

type MediaEntry struct {
	URI, Name               string
	Pending, Missing, Moved bool
	Expires                 int64
	FD                      int
	Available               uint64
	Emulated                bool
}

type MediaCall func(MediaAction, Publication) (MediaEntry, error)

// Use the same committed size and local digest even without an upstream hash.
func (e *Engine) mediaStream(ctx context.Context, src *os.File, dst *os.File, t Task) error {
	h := sha256.New()
	var n int64
	buf := make([]byte, transferBufferKiB<<kibShift)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		count, err := src.Read(buf)
		if count > emptyCount {
			n += int64(count)
			if n > t.Resource.Size {
				return ErrPrivateCopy
			}
			h.Write(buf[:count])
			if dst != nil {
				if _, writeErr := dst.Write(buf[:count]); writeErr != nil {
					return writeErr
				}
				e.mu.Lock()
				e.running[t.ID].publicRemaining -= int64(count)
				e.mu.Unlock()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if n != t.Resource.Size || hex.EncodeToString(h.Sum(nil)) != t.FinalSHA256 || !t.acceptsDigest() {
		return ErrPrivateCopy
	}
	if dst != nil {
		return dst.Sync()
	}
	return nil
}

// The only public target is external_primary. The descriptor reports
// available bytes after truncation. Account for outstanding writes once.
func (e *Engine) reserveMedia(t Task, entry MediaEntry) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	needed := t.Resource.Size
	for id, r := range e.running {
		if id == t.ID {
			continue
		}
		select {
		case <-r.ready:
			needed += r.publicRemaining
			if entry.Emulated {
				other := e.tasks[id]
				needed += max(other.Resource.Size-other.Committed, emptyBytes)
			}
		default:
		}
	}
	if _, err := (Volume{Available: entry.Available}).budget(needed); err != nil {
		return err
	}
	r := e.running[t.ID]
	r.publicRemaining = t.Resource.Size
	r.emulated = entry.Emulated
	return nil
}

func (e *Engine) mediaFile(ctx context.Context, t Task, write bool) error {
	action := MediaRead
	if write {
		action = MediaWrite
	}
	start := time.Now()
	entry, err := e.Media(action, t.Media)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(entry.FD), t.Media.OriginalName)
	if f == nil {
		return os.ErrInvalid
	}
	if write {
		if err = e.reserveMedia(t, entry); err != nil {
			return errors.Join(err, f.Close())
		}
		var src *os.File
		src, err = os.Open(t.TempPath)
		if err == nil {
			err = errors.Join(e.mediaStream(ctx, src, f, t), src.Close())
		}
	} else {
		err = e.mediaStream(ctx, f, nil, t)
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		log.Printf(mediaTrace, t.ID, action, t.Resource.Size, time.Since(start).Milliseconds())
	}
	return err
}

// MediaProvider can assign a numbered name on rename or only at release.
func (m Publication) acceptsName(name string) bool {
	if name == m.OriginalName {
		return true
	}
	ext := filepath.Ext(m.OriginalName)
	prefix := strings.TrimSuffix(m.OriginalName, ext) + mediaLeft
	suffix := mediaRight + ext
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix))
	return err == nil && n > emptyCount
}

// Inspect without ever allocating, writing or releasing a row. A missing
// result after a possible release is not evidence that publication failed.
func (e *Engine) inspectMedia(ctx context.Context, t *Task) error {
	m := &t.Media
	if m.Token == emptyString {
		return nil
	}
	entry, err := e.Media(MediaFind, *m)
	if err != nil || entry.URI == emptyString && (!entry.Missing || m.Renaming || m.Intent || m.URI == emptyString) {
		return e.reviewMedia(t)
	}
	if entry.URI == emptyString {
		m.Replaces = m.URI
		m.Token, m.URI, m.Name = emptyString, emptyString, emptyString
		m.Expires = emptyBytes
		m.Review = false
		return e.save(ctx, *t)
	}
	if m.URI != emptyString && m.URI != entry.URI {
		return e.reviewMedia(t)
	}
	m.URI, m.Expires = entry.URI, entry.Expires
	if !entry.Pending {
		if !m.Intent || m.Name == emptyString || !m.acceptsName(entry.Name) {
			return e.reviewMedia(t)
		}
		m.Name = entry.Name
		if e.mediaFile(ctx, *t, false) != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return e.reviewMedia(t)
		}
		return e.commitMedia(ctx, t)
	}
	// A previous release is no longer in flight and this exact row is pending.
	temporary := mediaPrefix + m.Token + filepath.Ext(m.OriginalName)
	// MediaProvider can move the bytes before its database update fails,
	// including when clearing IS_PENDING. Verify the original descriptor
	// before clearing intent: opening it for write could publish a second copy.
	if m.Intent || m.Renaming && entry.Name == temporary {
		if err = e.mediaFile(ctx, *t, false); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return e.reviewMedia(t)
		}
	}
	if entry.Name != temporary || m.Name != emptyString {
		if !m.acceptsName(entry.Name) || m.Name != emptyString && m.Name != entry.Name {
			return e.reviewMedia(t)
		}
		m.Name = entry.Name
	}
	m.Renaming, m.Intent, m.Review = false, false, false
	if t.Error == mediaUnclear {
		t.Error = emptyString
	}
	return e.save(ctx, *t)
}

func (e *Engine) reviewMedia(t *Task) error {
	t.Media.Review = true
	t.Error = mediaUnclear
	return errors.Join(ErrMediaUnclear, e.save(context.Background(), *t))
}

// M0.2 kept verified private bytes under the final basename. Only move
// a matching file, and never replace a generation-specific temp file.
func stageLegacy(ctx context.Context, t Task) error {
	if t.Media.OriginalName != emptyString {
		return nil
	}
	if _, err := os.Lstat(t.TempPath); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ok, err := matchesFile(ctx, t, t.Path)
	if err != nil || !ok {
		return errors.Join(err, ErrPrivateCopy)
	}
	return publishExclusive(t.Path, t.TempPath)
}

func (e *Engine) saveMedia(ctx context.Context, t *Task, progress func(Task)) error {
	if progress != nil {
		progress(*t)
	}
	if !ownedTemp(*t) || t.Committed != t.Resource.Size || !t.acceptsDigest() || t.FinalSHA256 == emptyString {
		return ErrPrivateCopy
	}
	if err := e.inspectMedia(ctx, t); err != nil || t.State == StateCompleted {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := stageLegacy(ctx, *t); err != nil {
		return err
	}
	ok, err := matchesFile(ctx, *t, t.TempPath)
	if errors.Is(err, os.ErrNotExist) {
		return ErrPrivateCopy
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrPrivateCopy
	}
	m := &t.Media
	if m.Token == emptyString {
		m.Volume, m.Folder = mediaVolume, mediaFolder
		if m.OriginalName == emptyString {
			m.OriginalName = filepath.Base(t.Path)
		}
		m.Token = rand.Text()
		if err = e.save(ctx, *t); err != nil {
			m.Token = emptyString
			return err
		}
		row, insertErr := e.Media(MediaInsert, *m)
		if insertErr != nil || row.URI == emptyString {
			return e.reviewMedia(t)
		}
		m.URI, m.Expires = row.URI, row.Expires
		if err = e.save(context.WithoutCancel(ctx), *t); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// A named row can be reused after an interrupted release. Never trust size alone.
	if m.Name == emptyString || e.mediaFile(ctx, *t, false) != nil {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = e.mediaFile(ctx, *t, true); err != nil {
			return err
		}
		if err = e.mediaFile(ctx, *t, false); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if m.Name == emptyString {
		m.Renaming = true
		if err = e.save(ctx, *t); err != nil {
			m.Renaming = false
			return err
		}
		row, renameErr := e.Media(MediaRename, *m)
		if renameErr != nil {
			return errors.Join(renameErr, e.inspectMedia(context.WithoutCancel(ctx), t))
		}
		if !row.Pending || row.URI != m.URI || !m.acceptsName(row.Name) {
			return e.reviewMedia(t)
		}
		m.Name, m.Expires, m.Renaming = row.Name, row.Expires, false
		if err = e.save(context.WithoutCancel(ctx), *t); err != nil {
			return err
		}
	}
	// Serialize the final decision with cancelTask. Stop waits for the writer,
	// so after intent wins no caller can remove this row.
	e.mu.Lock()
	stopped := e.stopping[t.ID] || ctx.Err() != nil
	if !stopped {
		m.Intent = true
	}
	e.mu.Unlock()
	if stopped {
		return context.Canceled
	}
	durable := context.WithoutCancel(ctx)
	if err = e.save(durable, *t); err != nil {
		m.Intent = false
		return err
	}
	if progress != nil {
		progress(*t)
	}
	_, releaseErr := e.Media(MediaRelease, *m)
	if err = e.inspectMedia(durable, t); err != nil {
		return err
	}
	if t.State != StateCompleted {
		return errors.Join(releaseErr, ErrPublishing)
	}
	return nil
}

func (e *Engine) commitMedia(ctx context.Context, t *Task) error {
	done := *t
	done.State, done.CompletedAt, done.Error = StateCompleted, time.Now().UTC(), emptyString
	done.Media.Cleanup, done.Media.Review = true, false
	done.ResumeOnStartup = false
	r := done.Resource
	h := store.History{TargetOS: t.Media.TargetOS, TargetArch: t.Media.TargetArch, TargetVariant: t.Media.TargetVariant, TaskID: t.ID, ContentURI: done.Media.URI, DisplayName: done.Media.Name, OriginalName: done.Media.OriginalName, OriginalURL: r.URL, Tag: r.Tag, Source: t.Source,
		AssetID: r.AssetID, ReleaseID: r.ReleaseID, Size: r.Size, CompletedAt: done.CompletedAt, Verified: done.Verified(), Prerelease: r.Prerelease,
		UpdatedAt: r.UpdatedAt, SHA256: r.SHA256, DigestSource: r.DigestSource, FinalSHA256: t.FinalSHA256, CatalogOrigin: t.CatalogOrigin, ExpectedSHA256: t.ExpectedSHA256}
	if err := e.db.CompleteMedia(ctx, r.Owner+mediaSep+r.Repo, r.RepositoryID, h, done); err != nil {
		return err
	}
	*t = done
	e.publishTask(done)
	return e.cleanMedia(t)
}

func (e *Engine) cleanMedia(t *Task) error {
	if t.State == StateCanceled && t.Media.Token != emptyString {
		row, err := e.Media(MediaFind, t.Media)
		if err != nil {
			return err
		}
		if row.URI == emptyString && !row.Missing {
			return ErrMediaUnclear
		}
		if row.URI != emptyString {
			if !row.Pending || row.URI != t.Media.URI {
				return ErrMediaUnclear
			}
			if _, err = e.Media(MediaDelete, t.Media); err != nil {
				return err
			}
		}
	}
	if err := cleanupCanceledTemp(*t); err != nil {
		return err
	}
	t.Media.Cleanup = false
	err := e.db.SaveTask(context.Background(), t.ID, *t)
	if err == nil {
		e.publishTask(*t)
	} else {
		t.Media.Cleanup = true
	}
	log.Printf(mediaCommit, t.ID, t.State, t.State == StateCompleted, err == nil)
	return err
}

// RecoverMedia is called before accepting grants. It only reconciles existing
// rows and retries owned cleanup. It cannot initiate a transfer or publish.
func (e *Engine) RecoverMedia(ctx context.Context) error {
	var failures []error
	for _, t := range e.Tasks() {
		switch {
		case t.Media.Cleanup && (t.State == StateUnknown || t.State == StateCanceled || t.State == StateCompleted):
			failures = append(failures, e.cleanMedia(&t))
		case t.State == StateFinalizing && t.Media.Token != emptyString:
			failures = append(failures, e.inspectMedia(ctx, &t))
		case t.State == StateCompleted && t.Media.URI == emptyString:
			// M0.2 verified a file in the private directory only. No public history.
			t.State = StateFinalizing
			t.CompletedAt = time.Time{}
			failures = append(failures, e.save(ctx, t))
		}
	}
	return errors.Join(failures...)
}

// RecheckMedia never creates a replacement or starts a network operation.
func (e *Engine) RecheckMedia(ctx context.Context, id string, end bool) error {
	e.mu.Lock()
	t, ok := e.tasks[id]
	busy := e.running[id] != nil || e.stopping[id]
	e.mu.Unlock()
	if !ok || busy || t.State != StateFinalizing {
		return ErrPublishing
	}
	err := e.inspectMedia(ctx, &t)
	if !end || !errors.Is(err, ErrMediaUnclear) || !t.Media.Review || ctx.Err() != nil {
		return err
	}
	t.State, t.Media.Ended, t.Media.Cleanup = StateUnknown, time.Now().UTC(), true
	t.Media.Review = false
	t.Error = mediaUnclear
	if err = e.save(ctx, t); err != nil {
		return err
	}
	return e.cleanMedia(&t)
}

// ForgetUnknown is independent of indexed history and never touches files.
func (e *Engine) ForgetUnknown(ctx context.Context, shown Task) error {
	e.mu.Lock()
	t := e.tasks[shown.ID]
	e.mu.Unlock()
	if t.State != StateUnknown || t.Media.Cleanup || t.Generation != shown.Generation || t.Media.Token != shown.Media.Token {
		return ErrPublishing
	}
	if err := e.db.ForgetUnpublished(ctx, t.ID, t); err != nil {
		return err
	}
	e.mu.Lock()
	delete(e.tasks, t.ID)
	e.mu.Unlock()
	return nil
}

const mediaUnavailable = "saved media is missing or replaced"

var ErrMediaMissing = errors.New(mediaUnavailable)

const apkManifest = "AndroidManifest.xml"
const invalidArchive = "not a standalone Android package"

var ErrInvalidAPK = errors.New(invalidArchive)

// Open the granted descriptor directly. Scoped storage can deny re-opening
// /proc/self/fd even when the same content URI is readable. PackageInstaller
// handles manifest semantics, split requirements and signature verification.
func (e *Engine) CheckInstall(ctx context.Context, t Task) error {
	if err := e.CheckSaved(ctx, t, false); err != nil {
		return err
	}
	entry, err := e.Media(MediaRead, t.Media)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(entry.FD), t.Media.OriginalName)
	if f == nil {
		return os.ErrInvalid
	}
	defer f.Close()
	archive, err := zip.NewReader(f, t.Resource.Size)
	if err != nil {
		return errors.Join(ErrInvalidAPK, err)
	}
	for _, member := range archive.File {
		if member.Name == apkManifest && member.UncompressedSize64 > emptyCount {
			return nil
		}
	}
	return ErrInvalidAPK
}

// CheckSaved reopens only the recorded URI. Do not interpret a denied query
// as deletion or use a matching size as proof of content.
func (e *Engine) CheckSaved(ctx context.Context, t Task, share bool) error {
	if t.State != StateCompleted || t.Media.URI == emptyString || e.Media == nil {
		return ErrMediaUnclear
	}
	row, err := e.Media(MediaFind, t.Media)
	if err != nil {
		return ErrMediaUnclear
	}
	if row.Missing || row.Moved {
		return ErrMediaMissing
	}
	if row.URI != t.Media.URI || row.Pending || row.Name == emptyString {
		return ErrMediaUnclear
	}
	if row.Name != t.Media.Name {
		return ErrMediaMissing
	}
	if err = e.mediaFile(ctx, t, false); err != nil {
		if errors.Is(err, ErrPrivateCopy) {
			return ErrMediaMissing
		}
		return errors.Join(ErrMediaUnclear, err)
	}
	if share && ctx.Err() == nil {
		_, err = e.Media(MediaShare, t.Media)
		return err
	}
	return ctx.Err()
}

// SavedMedia reconstructs read-only file references after task cleanup.
// Never substitute the public display name for the upstream identity.
func (e *Engine) SavedMedia(ctx context.Context) (map[string][]Task, error) {
	entries, err := e.db.Library(ctx)
	if err != nil {
		return nil, err
	}
	files := make(map[string][]Task)
	for _, entry := range entries {
		owner, repo, _ := strings.Cut(entry.Repo, mediaSep)
		for _, h := range entry.History {
			if h.ContentURI == emptyString || h.OriginalURL == emptyString || h.FinalSHA256 == emptyString {
				continue
			}
			t := Task{ID: h.TaskID, State: StateCompleted, CompletedAt: h.CompletedAt, Committed: h.Size, FinalSHA256: h.FinalSHA256, ExpectedSHA256: h.ExpectedSHA256, CatalogOrigin: h.CatalogOrigin,
				Resource: Resource{Owner: owner, Repo: repo, RepositoryID: entry.RepositoryID, ReleaseID: h.ReleaseID, Tag: h.Tag, Prerelease: h.Prerelease, AssetID: h.AssetID, URL: h.OriginalURL, Size: h.Size, SHA256: h.SHA256, UpdatedAt: h.UpdatedAt, DigestSource: h.DigestSource},
				Media:    Publication{URI: h.ContentURI, Volume: mediaVolume, Folder: mediaFolder, OriginalName: h.OriginalName, Name: h.DisplayName, TargetOS: h.TargetOS, TargetArch: h.TargetArch, TargetVariant: h.TargetVariant}}
			files[h.OriginalURL] = append(files[h.OriginalURL], t)
		}
	}
	return files, nil
}
