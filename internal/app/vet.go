package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/fetch"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/textfmt"
	"github.com/dboeter/dotcrate/internal/vet"
)

// VetView is one vendored component as dotcrate review shows it: what changed
// since the newest upstream snapshot whose content the ledger approves
// (Base names that snapshot; empty means none qualifies and Files holds
// the whole component), the content gates' findings, and the digest an
// approval records. Approved says the ledger already holds Digest.
// Refused, when set, says why the component cannot be approved at all.
// ID names this view to Approve; it is empty for a refused view.
//
// BaseLabel says in words what Files starts from. Destinations names
// the runtimes that select the component. A review of a staged update
// (ReviewUpdate) also sets Update, CurrentPin and ProposedPin, and
// Current: the diff from the files in the config now to the proposed
// ones, when those differ from the approved base.
type VetView struct {
	ID           string
	Key          string // origin/name
	Type         ComponentType
	Source       string // the directory under upstream/ its files resolve into
	Digest       string
	Base         string
	BaseLabel    string
	Files        []FileDiff
	Findings     []FindingView
	Approved     bool
	Refused      string
	Destinations []string
	Update       string
	Current      []FileDiff
	CurrentPin   string
	ProposedPin  string
}

// ErrDigestChanged is Approve's refusal when the component's files
// changed after Vet showed them.
var ErrDigestChanged = errors.New("the component changed since it was shown; run dotcrate review again")

// ErrUnknownReview is Approve's refusal for an ID that Vet did not issue
// in this session, or that was already used.
var ErrUnknownReview = errors.New("no such review: approve only a component Vet showed in this session")

// review is what Vet showed under one ID: Approve trusts the session's
// copy, never a view the caller passes back.
type review struct {
	key    string
	typ    ComponentType
	digest string
}

// Vet returns the views dotcrate review shows, holding the repo lock shared.
// With an empty key it returns every selected vendored component the
// ledger does not approve, or cannot approve; with origin/name it
// returns that vendored component (every type sharing the key), selected
// or not, approved or not. A malformed ledger fails.
func (s *Session) Vet(key string) ([]VetView, error) {
	if key == "" {
		return s.VetBefore(nil)
	}
	return s.vetItems(func() ([]vet.Item, error) { return s.vendoredByKey(key) })
}

// VetBefore is Vet with an empty key as far as that is known before a fetch of
// sources (plan.Config.Before).
func (s *Session) VetBefore(sources []string) ([]VetView, error) {
	return s.vetItems(func() ([]vet.Item, error) {
		cfg, err := plan.Config{RepoRoot: s.repo}.Before(sources)
		if err != nil {
			return nil, err
		}
		return vet.Pending(cfg)
	})
}

func (s *Session) vetItems(find func() ([]vet.Item, error)) ([]VetView, error) {
	var out []VetView
	err := s.withLock(flock.AcquireShared, func() error {
		ledger, err := vet.Load(s.repo)
		if err != nil {
			return err
		}
		items, err := find()
		if err != nil {
			return err
		}
		for _, it := range items {
			v, err := s.vetView(it, ledger)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// vendoredByKey returns the vendored components whose origin/name is
// key, after overrides resolve.
func (s *Session) vendoredByKey(key string) ([]vet.Item, error) {
	discovered, err := components.Discover(s.repo)
	if err != nil {
		return nil, err
	}
	var out []vet.Item
	for _, c := range discovered {
		if c.Key() != key {
			continue
		}
		it, vendored, err := vet.Inspect(s.repo, c)
		if err != nil {
			return nil, err
		}
		if vendored {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		if slices.ContainsFunc(discovered, func(c components.Component) bool { return c.Key() == key }) {
			return nil, fmt.Errorf("%s is not vendored; only vendored components need approval", textfmt.EscapeLine(key))
		}
		return nil, fmt.Errorf("no component %s (want origin/name)", textfmt.EscapeLine(key))
	}
	return out, nil
}

func (s *Session) vetView(it vet.Item, ledger vet.Ledger) (VetView, error) {
	v := VetView{Key: it.Key(), Type: typeOf(it.Component.Type), Source: it.Source, Destinations: s.destinations(s.draft, it.Component)}
	if it.Err != nil {
		v.Refused = it.Err.Error()
		return v, nil
	}
	v.Digest, v.Approved = it.Digest, ledger.Approved(it.Digest)
	findings, err := check.Component(plan.Config{RepoRoot: s.repo}, it.Component)
	if err != nil {
		return v, err
	}
	v.Findings = findingViews(findings)
	base, old, err := s.approvedBase(it, ledger)
	if err != nil {
		return v, err
	}
	v.Base, v.Files = base, diffTrees(old, it.Files)
	if base != "" {
		v.BaseLabel = "approved snapshot " + base
	}
	id, err := newReviewID()
	if err != nil {
		return v, err
	}
	if s.reviews == nil {
		s.reviews = map[string]review{}
	}
	v.ID, s.reviews[id] = id, review{key: v.Key, typ: v.Type, digest: v.Digest}
	return v, nil
}

// approvedBase finds the component in each kept snapshot of its source,
// newest first, by its path under upstream/<source>/, and returns the
// first whose content the ledger approves, with that content. None
// qualifying returns an empty base and no files, so the diff shows the
// whole component. The gate always hashes the live tree; this only
// picks what the diff starts from.
func (s *Session) approvedBase(it vet.Item, ledger vet.Ledger) (string, map[string][]byte, error) {
	snaps, err := fetch.Snapshots(core.SnapshotDir(s.home, s.repo), it.Source)
	if err != nil {
		return "", nil, err
	}
	for i := len(snaps) - 1; i >= 0; i-- {
		files, err := snapshotComponent(filepath.Join(snaps[i], filepath.FromSlash(it.Rel)), it.Component)
		if err != nil {
			return "", nil, err
		}
		if len(files) > 0 && ledger.Approved(vet.DigestFiles(files)) {
			return filepath.Base(snaps[i]), files, nil
		}
	}
	return "", map[string][]byte{}, nil
}

// snapshotComponent reads a component's files from a snapshot as the
// digest keys them; an agent definition's one path is its file name.
func snapshotComponent(p string, c components.Component) (map[string][]byte, error) {
	// an ancestor stored as a file (a symlinked skills/ the source later
	// made a directory) means the component is absent from this snapshot
	fi, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
		return nil, nil
	case err != nil:
		return nil, err
	case c.Type != components.Agent && !fi.IsDir():
		return nil, nil // a stored symlink where the skill's directory is now
	}
	if c.Type == components.Agent {
		data, ok, err := fetch.ReadSnapshotFile(p)
		if err != nil || !ok {
			return nil, err
		}
		return map[string][]byte{path.Base(filepath.ToSlash(c.Path)): data}, nil
	}
	return fetch.ReadTree(p)
}

// Approve appends the digest of the view Vet issued as id to the
// ledger, holding the repo lock exclusively. It takes an ID, not a view,
// so a caller cannot approve content Vet never showed; an ID from
// another session, or one already used, fails with ErrUnknownReview. It
// inspects the component again and refuses with ErrDigestChanged when
// its files no longer match what Vet showed. An approved digest is not
// appended twice. Once the ledger holds the digest it recomputes, so the
// findings drop the vetted warning; a failed recompute is not an error.
func (s *Session) Approve(id string) error {
	r, ok := s.reviews[id]
	if !ok {
		return ErrUnknownReview
	}
	err := s.withLock(flock.Acquire, func() error {
		ledger, err := vet.Load(s.repo)
		if err != nil {
			return err
		}
		items, err := s.vendoredByKey(r.key)
		if err != nil {
			return err
		}
		for _, it := range items {
			if typeOf(it.Component.Type) != r.typ {
				continue
			}
			if it.Err != nil || it.Digest != r.digest {
				return fmt.Errorf("%s: %w", textfmt.EscapeLine(r.key), ErrDigestChanged)
			}
			if !ledger.Approved(it.Digest) {
				e, err := it.EntryAt(s.repo, time.Now().UTC().Format("2006-01-02"))
				if err != nil {
					return err
				}
				if err := vet.Append(s.repo, e); err != nil {
					return err
				}
			}
			// The approval is written; a failed recompute only leaves the
			// old findings until the next Refresh, so it is not Approve's
			// error (docs/architecture/facade.md, the Approve(id) row).
			s.ledger, s.ledgerErr = vet.Load(s.repo)
			_ = s.recompute()
			return nil
		}
		return fmt.Errorf("%s: %w", textfmt.EscapeLine(r.key), ErrDigestChanged)
	})
	if err == nil {
		delete(s.reviews, id)
	}
	return err
}

func newReviewID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// IsUnapproved reports the install gate's refusal: a selected vendored
// component waits for approval. It is a predicate, not a sentinel, so a
// front end can offer the review without importing internal/vet.
func IsUnapproved(err error) bool { return errors.Is(err, vet.ErrUnapproved) }
