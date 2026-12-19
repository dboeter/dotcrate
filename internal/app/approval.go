package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
	"github.com/dboeter/dotcrate/internal/flock"
	"github.com/dboeter/dotcrate/internal/plan"
	"github.com/dboeter/dotcrate/internal/vet"
)

// ApprovalState is the approval state of a component in the config now
// (ComponentView.Approval).
type ApprovalState string

const (
	ApprovalOwn         ApprovalState = "own"          // an own component: no approval needed
	ApprovalApproved    ApprovalState = "approved"     // dotcrate.vetted holds its digest
	ApprovalNeedsReview ApprovalState = "needs-review" // vendored, and its digest is not approved
	ApprovalRefused     ApprovalState = "refused"      // vendored, and it can never be approved
)

// ErrPlanChanged is RunInstall's refusal when the plan it would apply
// differs from the one the caller previewed.
var ErrPlanChanged = errors.New("the install plan changed since it was previewed: preview it again")

// componentID is a component's identity across the facade: its type,
// origin and shipped name. Unlike origin/name it tells a skill from an
// agent definition of the same name, and an override does not change it.
func componentID(c components.Component) string {
	return c.Type.Dir() + "/" + c.Origin + "/" + c.Name
}

// readVetted inspects every discovered vendored component and reads the
// ledger, so Components can show approval without hashing outside the
// lock. A ledger that does not parse approves nothing here; check's
// vetted gate reports it. Callers hold the repo lock.
func (s *Session) readVetted() error {
	discovered, err := components.Discover(s.repo)
	if err != nil {
		return err
	}
	vetted := map[string]vet.Item{}
	for _, c := range discovered {
		it, vendored, err := vet.Inspect(s.repo, c)
		if err != nil {
			// an unreadable component cannot be approved as it is
			vetted[componentID(c)] = vet.Item{Component: c, Err: err}
			continue
		}
		if vendored {
			vetted[componentID(c)] = it
		}
	}
	s.vetted = vetted
	s.ledger, s.ledgerErr = vet.Load(s.repo)
	s.readHistory()
	return s.readUpdateFingerprints()
}

// approvalOf fills v's approval fields from the cached gate views.
func (s *Session) approvalOf(v *ComponentView) {
	v.Approval = ApprovalOwn
	if it, ok := s.vetted[v.ID]; ok {
		v.Vendored, v.Source, v.Pins = true, it.Source, s.pinsOf(it)
		switch {
		case it.Err != nil:
			v.Approval, v.Refused = ApprovalRefused, it.Err.Error()
		case s.ledger.Approved(it.Digest):
			v.Approval, v.Digest = ApprovalApproved, it.Digest
		default:
			v.Approval, v.Digest = ApprovalNeedsReview, it.Digest
		}
	}
	v.Update = s.updateState(v.ID)
}

// pinsOf returns the pins of the sources.yml entries that provide it: the
// most specific entry at or above its path, or, when there is none, the
// entries that each fill a part of it. Another entry of the same source
// can have another pin.
func (s *Session) pinsOf(it vet.Item) []string {
	if it.Source == "" {
		return nil
	}
	at := it.Source
	if it.Rel != "" {
		at += "/" + it.Rel
	}
	host := ""
	var parts []string
	for _, src := range s.sources {
		p := strings.TrimSuffix(src.ContentPath, "/")
		if p == at || strings.HasPrefix(at, p+"/") {
			if len(p) > len(host) {
				host = p
				parts = nil
				if pin := s.pins["upstream/"+src.ContentPath]; pin != "" {
					parts = []string{pin}
				}
			}
		} else if pin := s.pins["upstream/"+src.ContentPath]; host == "" && pin != "" &&
			strings.HasPrefix(p, at+"/") && !slices.Contains(parts, pin) {
			parts = append(parts, pin)
		}
	}
	return parts
}

// PlanDigest fingerprints the complete install plan the staged config
// composes: every record, the bytes it would place (a merge or seed by
// its source file), and every status verdict with the action install
// takes on a STALE one. It is empty when the plan does not compose.
// RunInstall refuses when the plan it would apply has another digest, so
// a preview cannot go stale unnoticed.
func (s *Session) PlanDigest() string { return s.planDigest }

func planDigest(cfg plan.Config, records []plan.Record, verdicts []core.Verdict) string {
	h := sha256.New()
	field := func(b []byte) {
		_, _ = fmt.Fprintf(h, "%d\x00", len(b))
		h.Write(b)
	}
	for _, r := range records {
		field([]byte(r.Line()))
		var data []byte
		var err error
		// what the record places: a merge fragment from its renderer
		// when it names one (hook registrations, ADR 0009), else its file
		switch {
		case r.Kind == plan.KindSeed, r.Kind == plan.KindMerge && r.Renderer == "":
			data, err = os.ReadFile(r.Source)
		default:
			data, err = core.Render(cfg, r)
		}
		if err != nil {
			// what install would hit; still a fact the digest must cover
			data = []byte("error: " + err.Error())
		}
		sum := sha256.Sum256(data)
		field(sum[:])
	}
	for _, v := range verdicts {
		field([]byte(v.String()))
		field([]byte(v.Action))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// RunInstall is RunProgress("install") that applies only the plan the
// caller previewed: after install's fetch and checks, under the
// exclusive repo lock, it recomposes the plan and refuses with
// ErrPlanChanged, before any runtime mutation, when its PlanDigest
// differs from want. An empty want installs whatever the plan is, as
// RunProgress does.
func (s *Session) RunInstall(ctx context.Context, want string, progress func(line string)) (Report, error) {
	if progress == nil {
		progress = func(string) {}
	}
	return s.runSaved(flock.Acquire, Report{Verb: "install"}, func(rep *Report) error {
		return s.install(ctx, rep, progress, want)
	})
}
