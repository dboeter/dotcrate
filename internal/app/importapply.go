package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

// ErrStaleImport: something the preview showed is different now, so the
// import would not do what the user agreed to. Preview again.
var ErrStaleImport = errors.New("something that the preview showed has changed")

// ImportReport is what an import did.
type ImportReport struct {
	Preview ImportPreview
	// Already: the config held an equal component, so nothing was copied.
	Already bool
	// Findings are the check findings the import added: they concern the
	// new component, or a plan that now selects it.
	Findings []FindingView
}

// Import copies one component into the config, exactly as the preview
// with this id showed it. Under the repo lock and the machine lock it
// reads everything again, before the copy and once more right before the
// component appears in the config, and refuses with ErrStaleImport when
// the id no longer fits. It writes nothing else: no manifest, no install
// record and no runtime's directory. An import that already happened is
// not an error, so a retry is safe.
func (s *Session) Import(ctx context.Context, typ ComponentType, name, from, id string) (ImportReport, error) {
	if len(s.Dirty()) > 0 {
		return ImportReport{}, ErrUnsaved
	}
	var rep ImportReport
	err := s.withLock(flock.Acquire, func() error {
		if err := s.reload(); err != nil {
			return err
		}
		if err := core.ClearImport(s.home, s.repo); err != nil { // a killed import's
			return err
		}
		before := s.Findings()
		p, err := s.previewImport(ctx, typ, name, from)
		if err != nil {
			return err
		}
		rep.Preview = p
		if p.InConfig {
			rep.Already = true
			return nil
		}
		if p.ID != id {
			return ErrStaleImport
		}
		im := s.importOf(ctx, p)
		im.Unchanged = func() error {
			// the manifests too: an editor takes no lock
			if err := s.reload(); err != nil {
				return fmt.Errorf("%w: %w", ErrStaleImport, err)
			}
			now, err := s.previewImport(ctx, typ, name, from)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrStaleImport, err)
			}
			if now.ID != id {
				return ErrStaleImport
			}
			return nil
		}
		if err := core.ApplyImport(ctx, s.home, im); err != nil {
			return err
		}
		if err := s.rescan(); err != nil {
			return fmt.Errorf("%s was imported, but the config could not be read again: %w; to undo the import, delete %s",
				p.Dest, err, filepath.Join(s.repo, filepath.FromSlash(p.Dest)))
		}
		for _, f := range s.Findings() {
			if !slices.Contains(before, f) {
				rep.Findings = append(rep.Findings, f)
			}
		}
		return nil
	})
	return rep, err
}

// importOf is the copy that p describes, for core.
func (s *Session) importOf(ctx context.Context, p ImportPreview) core.Import {
	im := core.Import{RepoRoot: s.repo, Dest: p.Dest, Directory: p.Type != Agents}
	sc := s.reader(ctx)
	for _, f := range p.Files {
		im.Files = append(im.Files, core.ImportFile{
			Path: strings.TrimPrefix(f.To, p.Dest+"/"), Size: f.Size, SHA256: f.SHA256, Executable: f.Executable,
			Open: func() (io.ReadCloser, error) { return sc.open(f.From) },
		})
	}
	return im
}

// open opens the regular file at p, with no link on the way to it.
func (s *scanner) open(p string) (io.ReadCloser, error) {
	at := s.locate(p)
	if at.state != FoundOK {
		return nil, fmt.Errorf("%s cannot be read: %s", p, at.reason)
	}
	if !at.info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", p)
	}
	return s.openSame(p, at.info)
}
