package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/adapters"
	"github.com/dboeter/dotcrate/internal/check"
	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
)

// ConfigView is what a config has and needs. It is a copy, so it is no way to
// change the config.
type ConfigView struct {
	Components []ComponentView
	Records    []RecordView
	Findings   []FindingView
	Status     []VerdictView
	Needs      []Need
}

// Before shows the config as far as it is known before a fetch of sources
// (plan.Config.Before), and all of it when there are none. It holds the repo lock
// shared while it reads.
func (s *Session) Before(sources []string) (ConfigView, error) {
	if len(sources) == 0 {
		return s.view(s.Dirty()), nil
	}
	known := *s
	err := s.withLock(flock.AcquireShared, func() error {
		cfg, err := s.cfg().Before(sources)
		if err != nil {
			return err
		}
		known.without, known.draft = cfg.Without, *cfg.Install
		known.content = slices.DeleteFunc(slices.Clone(s.content), func(f check.Finding) bool {
			return slices.ContainsFunc(sources, func(name string) bool {
				return strings.HasPrefix(f.Path, filepath.Join(s.repo, "upstream", name)+string(filepath.Separator))
			})
		})
		return known.recompute()
	})
	known.refuseAgain()
	return known.view(nil), err
}

// refuseAgain makes one INVALID verdict of the STALE keys in a settings file
// that nobody can read. Install gives such a file up when no component has a key
// for it, but a hook that is to come can have one.
func (s *Session) refuseAgain() {
	var out []core.Verdict
	for _, v := range s.verdicts {
		at, _ := adapters.PlaceOf(s.home, v.Destination)
		hooks, _ := s.draft.Runtimes[at.Runtime].List(components.Hook.Dir())
		if v.Code == core.StatusStale && v.Key != "" && v.Reason != "" && at.Hooks && hooks.AwaitsAny() {
			v = core.Verdict{Code: core.StatusInvalid, Destination: v.Destination, Reason: v.Reason}
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	s.verdicts = out
}

func (s *Session) view(dirty []string) ConfigView {
	v := ConfigView{Components: s.Components(), Records: s.Records(), Findings: s.Findings(), Status: s.Status()}
	v.Needs = NeedsOf(dirty, s.PlanError(), v.Findings, v.Status, s.Sources())
	return v
}
