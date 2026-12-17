package core

import (
	"fmt"
	"os"

	"github.com/dboeter/dotcrate/internal/plan"
)

// Renderer returns the bytes to place for a record's source and
// destination paths. cfg is the config the plan was composed from, so a
// renderer that reads install.yml (the skill index) sees a staged draft
// as the planners did. Renderers send diagnostics to stderr and have no
// side effects; the core does all placement.
type Renderer func(cfg plan.Config, source, destination string) ([]byte, error)

var renderers = map[string]Renderer{
	// identity: pass-through formats install byte-for-byte.
	"identity": func(_ plan.Config, source, _ string) ([]byte, error) { return os.ReadFile(source) },
}

// RegisterRenderer registers fn under name; duplicate registration is a
// bug and panics.
func RegisterRenderer(name string, fn Renderer) {
	if _, dup := renderers[name]; dup {
		panic("core: duplicate renderer " + name)
	}
	renderers[name] = fn
}

func rendererFor(name string) (Renderer, bool) {
	fn, ok := renderers[name]
	return fn, ok
}

// Render returns the bytes a render record of the plan composed from cfg
// places, through its registered renderer. It mutates nothing;
// interfaces use it to diff a destination against what install would
// write.
func Render(cfg plan.Config, r plan.Record) ([]byte, error) {
	fn, ok := rendererFor(r.Renderer)
	if !ok {
		return nil, fmt.Errorf("unknown renderer %q", r.Renderer)
	}
	return fn(cfg, r.Source, r.Destination)
}
