package readme

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/github"
)

func (s *Service) index(t Target) index {
	var idx index
	if t.ID <= first || !readCache(s.file(t.ID, metaKey, t.Repo), &idx) || idx.Target != t || !safePath(idx.Ref) || !safePath(idx.Default) {
		return index{}
	}
	return idx
}

func (b *Book) use(p page) {
	b.Path = p.Path
	b.Digest = p.Digest
	b.Text = string(p.Data)
	b.Checked = p.Checked
}

// Prepare captures the account and cache generation before the worker is
// queued. A delayed read must not repopulate a cleared or revoked cache.
func (s *Service) Prepare(req Request, inspect Inspect) func(context.Context, func(Book, bool)) error {
	stamp := s.start(req.ID)
	return func(ctx context.Context, publish func(Book, bool)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.valid(req.ID, stamp) {
			return ErrRevoked
		}
		cached, err := s.cached(ctx, req, stamp, inspect)
		if err != nil {
			return err
		}
		if cached.Text != empty {
			publish(cached, !cached.Stale)
			if !cached.Stale {
				return nil
			}
		}
		b, err := s.load(ctx, req, inspect, stamp)
		if errors.Is(err, ErrMissing) && req.Path != empty && (req.Refresh || cached.Text != empty) {
			// The visible translation was removed. Reuse a remaining local
			// document without spending another parent or file request.
			b, err = s.cached(ctx, Request{Target: req.Target}, stamp, inspect)
			if err == nil && b.Text == empty {
				return ErrMissing
			}
		}
		if err != nil {
			return err
		}
		publish(b, true)
		return nil
	}
}

// Cached returns a readable local copy immediately, including stale copies for
// display during revalidation. It never authorizes external translation.
func (s *Service) Cached(ctx context.Context, req Request) (Book, error) {
	return s.cached(ctx, req, s.start(req.ID), nil)
}

func (s *Service) cached(ctx context.Context, req Request, t ticket, inspect Inspect) (Book, error) {
	idx := s.index(req.Target)
	if idx.ID == first {
		return Book{}, nil
	}
	if idx.Missing && time.Since(idx.Checked) < missingTTL && !req.Refresh {
		return Book{}, ErrMissing
	}
	owner, name, _ := strings.Cut(req.Repo, slash)
	if e := s.git.CheckRepositoryIdentity(ctx, owner, name, req.ID); e != nil {
		if errors.Is(e, github.ErrSubscriptionIdentity) {
			s.revoke(req.ID, t)
			return Book{}, ErrRevoked
		}
		return Book{}, e
	}
	for i, o := range idx.Options {
		if req.Path != empty && req.Path != o.Path {
			continue
		}
		b := Book{Target: req.Target, Ref: idx.Ref, Options: idx.Options, stamp: t, proof: new(atomic.Bool)}
		p, ok := s.cachedText(b, o.Path)
		if !ok {
			continue
		}
		b.use(p)
		// Older indexes omitted English links. Recover them from the already
		// validated default file without expiring the user's cached text.
		if inspect != nil && !idx.EnglishScanned && p.Path == idx.Default && !req.Refresh {
			for _, option := range discover(b, inspect) {
				if option.Path == b.Path && option.Lang != Default && idx.Options[i].Lang == Default {
					idx.Options[i].Lang = option.Lang
				}
				if option.Lang == English && option.Path != b.Path {
					idx.Options = append(idx.Options, option)
				}
			}
			idx.Options = ordered(idx.Options, idx.Default)
			b.Options = idx.Options
			idx.EnglishScanned = true
			s.put(ctx, b.ID, t, s.file(b.ID, metaKey, b.Repo), idx)
		}
		b.Stale = req.Refresh || time.Since(idx.Checked) >= fresh || time.Since(p.Checked) >= fresh || req.Path == empty && i != first
		if !s.Valid(b) {
			return Book{}, ErrRevoked
		}
		return b, nil
	}
	return Book{}, nil
}

func (s *Service) parent(ctx context.Context, t Target, stamp ticket) (github.Repository, error) {
	k := key(metaKey, number(t.ID), t.Repo, stamp.key())
	return share(ctx, s, stamp, k, func(ctx context.Context) (github.Repository, error) {
		p, err := s.git.ReadmeParent(ctx, t.Repo, t.ID)
		if errors.Is(err, github.ErrSubscriptionIdentity) || github.RepositoryUnavailable(err) || github.ReleaseAccessDenied(err) {
			s.revoke(t.ID, stamp)
			return github.Repository{}, ErrRevoked
		}
		return p, err
	})
}

func (idx *index) confirmLink(file string) bool {
	for i, o := range idx.Options {
		if o.Path == file && o.Lang < Default && !o.Directory && o.Link == uncheckedLink {
			idx.Options[i].Link = confirmedLink
			return true
		}
	}
	return false
}

func (s *Service) Load(ctx context.Context, req Request, inspect Inspect) (Book, error) {
	return s.load(ctx, req, inspect, s.start(req.ID))
}

func (s *Service) load(ctx context.Context, req Request, inspect Inspect, stamp ticket) (Book, error) {
	k := key(pageKey, number(req.ID), req.Repo, req.Path, strconv.FormatBool(req.Refresh), stamp.key())
	return share(ctx, s, stamp, k, func(ctx context.Context) (out Book, loadErr error) {
		ctx, cancel := context.WithTimeout(ctx, visitTimeout)
		defer cancel()
		r := round{s: s}
		defer func() { r.finish(req, out, loadErr) }()
		start := time.Now()
		parent, err := s.parent(ctx, req.Target, stamp)
		if err != nil {
			r.failure(stageParent, empty, start, err)
			return Book{}, err
		}
		if req.ID == first {
			req.ID = parent.ID
			stamp.Repo = s.start(req.ID).Repo
		}
		if !s.valid(req.ID, stamp) {
			return Book{}, ErrRevoked
		}
		idx := s.index(req.Target)
		b := Book{Target: req.Target, Ref: parent.DefaultBranch, stamp: stamp, verified: true}
		if idx.Ref != b.Ref {
			idx = index{binding: binding{req.Target, b.Ref}, Default: rootFile}
		}
		r.b = b
		r.b.Options = idx.Options
		selected := req.Path != empty && slices.ContainsFunc(idx.Options, func(o Option) bool { return o.Path == req.Path })
		if selected && req.Path != idx.Default {
			p, e := r.text(ctx, req.Path, false, true)
			if e != nil {
				if missing(e) {
					s.forget(ctx, &idx, req.Path, stamp)
					return Book{}, ErrMissing
				}
				return Book{}, e
			}
			b.use(p)
			if req.Refresh {
				// A translation can add links but cannot replace the default's
				// language index or renew its discovery timestamp.
				known := make(map[string]bool, len(idx.Options))
				for _, option := range idx.Options {
					known[option.Path] = true
				}
				for _, option := range discover(b, inspect) {
					if !known[option.Path] {
						idx.Options = append(idx.Options, option)
					}
				}
				idx.Options = ordered(idx.Options, idx.Default)
			}
			if idx.confirmLink(p.Path) || req.Refresh {
				s.put(ctx, b.ID, stamp, s.file(b.ID, metaKey, b.Repo), idx)
			}
			b.Options = idx.Options
			if !s.Valid(b) {
				return Book{}, ErrRevoked
			}
			return b, nil
		}
		p, e := r.text(ctx, idx.Default, true, true)
		var options []Option
		if e == nil {
			b.use(p)
			options = discover(b, inspect)
			idx.EnglishScanned = true
		} else if !missing(e) {
			return Book{}, e
		} else if selected {
			s.forget(ctx, &idx, req.Path, stamp)
			return Book{}, ErrMissing
		} else {
			b.Path = idx.Default
		}
		options = s.mergeKnown(b, options, idx.Options, idx.Default)
		idx.Default = b.Path
		r.b = b
		if e != nil || req.Refresh && (len(options) == first || options[first].Lang != Simplified) {
			found, de := r.directories(ctx, options)
			if de != nil && e != nil {
				return Book{}, de
			}
			if de == nil {
				options = found
			}
		}
		idx.Options = options
		r.b.Options = options
		idx.Checked = time.Now()
		idx.Missing = false
		for _, o := range options {
			// A manual default selection still discovers languages, but must
			// not load or switch to a higher-priority translation.
			if selected || o.Path == b.Path && b.Text != empty {
				break
			}
			if r.candidates >= maxCandidate {
				break
			}
			q, err := r.text(ctx, o.Path, false, req.Refresh)
			if err != nil {
				if missing(err) {
					idx.Options = slices.DeleteFunc(slices.Clone(idx.Options), func(c Option) bool { return c.Path == o.Path })
					continue
				}
				if errors.Is(err, ErrInvalid) || errors.Is(err, ErrLarge) {
					continue
				}
				if cached, ok := s.cachedText(b, o.Path); ok {
					b.use(cached)
					b.Stale = true
				}
				if b.Text == empty {
					return Book{}, err
				}
				// A failed language lookup does not invalidate a freshly read default.
				break
			}
			if p.Digest == q.Digest && p.Path != q.Path {
				idx.Options = slices.DeleteFunc(slices.Clone(idx.Options), func(c Option) bool { return c.Path == p.Path })
			}
			idx.confirmLink(q.Path)
			b.use(q)
			break
		}
		b.Options = idx.Options
		idx.Missing = b.Text == empty && len(idx.Options) == first
		if !s.Valid(b) {
			return Book{}, ErrRevoked
		}
		s.put(ctx, b.ID, b.stamp, s.file(b.ID, metaKey, b.Repo), idx)
		if b.Text == empty {
			return Book{}, ErrMissing
		}
		return b, nil
	})
}

func (s *Service) forget(ctx context.Context, idx *index, file string, stamp ticket) {
	idx.Options = slices.DeleteFunc(idx.Options, func(o Option) bool { return o.Path == file })
	s.put(ctx, idx.ID, stamp, s.file(idx.ID, metaKey, idx.Repo), idx)
}

func (s *Service) check(ctx context.Context, b Book) error {
	if !s.Valid(b) {
		return ErrRevoked
	}
	if !b.verified && (b.proof == nil || !b.proof.Load()) {
		p, err := s.parent(ctx, b.Target, b.stamp)
		if err != nil {
			return err
		}
		if p.DefaultBranch != b.Ref || !s.Valid(b) {
			return ErrStale
		}
		if b.proof != nil {
			b.proof.Store(true)
		}
	}
	return ctx.Err()
}

func utf8Text(data []byte) bool {
	return len(data) <= maxText && len(data) > first && utf8.Valid(data)
}
