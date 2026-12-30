package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
)

// NpxOrigin is where npx skills says it got a skill.
type NpxOrigin struct {
	// From is the address, or a directory on this computer. It is empty
	// when the list names none that can be shown: an address can hold a
	// password.
	From string
	// URL, Ref and Path are what dotcrate add needs to get the skill from
	// there: the git repository, the branch or tag (empty for the default
	// branch) and the directory ("." for the whole repository). They are
	// empty when it cannot.
	URL, Ref, Path string
}

// ImportSource is one git repository to add skills from.
type ImportSource struct {
	URL, Ref string
	Paths    []string
}

// ImportHandover is a skill that the config has and npx skills manages too.
type ImportHandover struct {
	Name string // the directory it has in ~/.agents/skills
	// Differs: a copy holds something that the config's does not, or could
	// not be compared. Taking the skill out of npx skills deletes that copy.
	// It says nothing about runtimes that DotCrate has no adapter for.
	Differs bool
}

// npxLockLimit is far above the list of anybody's skills.
const npxLockLimit = 4 << 20

// npxLock is the list that npx skills (github.com/vercel-labs/skills) keeps
// of what it installed for the whole user account.
func npxLock(home string) string {
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "skills", ".skill-lock.json")
	}
	return filepath.Join(home, ".agents", ".skill-lock.json")
}

// npxSkills reads that list: the origin of each skill, by the name of its
// directory. No list means no skills. An entry it cannot make sense of is
// listed without an origin.
func npxSkills(home string) (map[string]NpxOrigin, error) {
	p := npxLock(home)
	f, err := core.OpenRead(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", p)
	}
	data, err := io.ReadAll(io.LimitReader(f, npxLockLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > npxLockLimit {
		return nil, fmt.Errorf("%s is over %d bytes", p, npxLockLimit)
	}
	var lock struct {
		Skills map[string]json.RawMessage `json:"skills"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	out := map[string]NpxOrigin{}
	for name, raw := range lock.Skills {
		dir := npxDir(name)
		if dir == "" {
			continue
		}
		var e npxEntry
		_ = json.Unmarshal(raw, &e) // what does not fit stays empty
		o := e.origin(dir)
		if was, two := out[dir]; two && was != o {
			o = NpxOrigin{} // two names make one directory, and either can stand there
		}
		out[dir] = o
	}
	return out, nil
}

var notInNpxDir = regexp.MustCompile(`[^a-z0-9._]+`)

// npxDir is the directory that npx skills makes for a skill called name, or
// "" for a name in another script, which it treats in another way.
func npxDir(name string) string {
	dir := strings.Trim(notInNpxDir.ReplaceAllString(strings.ToLower(name), "-"), ".-")
	if !strings.ContainsAny(dir, "abcdefghijklmnopqrstuvwxyz0123456789") {
		return ""
	}
	return dir[:min(len(dir), 255)]
}

// npxMoved are the variables that move a runtime's skills directory for npx
// skills. DotCrate looks only below the home directory.
var npxMoved = []struct{ env, below, here string }{
	{"CLAUDE_CONFIG_DIR", "skills", ".claude/skills"},
	{"CODEX_HOME", "skills", ".codex/skills"},
	{"XDG_CONFIG_HOME", "opencode/skills", ".config/opencode/skills"},
}

// npxUnread lists the directories where npx skills can delete a copy that
// view does not hold: one that was not read, as behind a link, and one that
// a variable moved.
func npxUnread(view InventoryView) []string {
	var out []string
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, rt := range view.places() {
		for _, l := range rt.Locations {
			if l.Kind == string(Skills) && l.State != FoundOK && l.State != FoundAbsent {
				add(cmp.Or(l.Link, l.Path))
			}
		}
	}
	for _, m := range npxMoved {
		dir := strings.TrimSpace(os.Getenv(m.env))
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, filepath.FromSlash(m.below))
		there, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if here, herr := os.Stat(filepath.Join(view.Home, filepath.FromSlash(m.here))); err != nil || herr != nil || !os.SameFile(there, here) {
			add(p)
		}
	}
	return out
}

type npxEntry struct {
	SourceType string `json:"sourceType"`
	SourceURL  string `json:"sourceUrl"`
	Ref        string `json:"ref"`
	SkillPath  string `json:"skillPath"`
}

// Users paste the commands that an interface builds from an origin into a
// shell, and the list holds text from other people's repositories. So each
// part must be one plain word in every shell and no option, and an address
// must not hold a password: no quoting, just nothing else.
var (
	webAddress = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/+-]*)?$`)
	sshAddress = regexp.MustCompile(`^(ssh://([A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9.-]+(:[0-9]+)?/|[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9.-]+:)[A-Za-z0-9._~/+-]+$`)
	gitRef     = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/+-]*$`)
)

func (e npxEntry) origin(dir string) NpxOrigin {
	var o NpxOrigin
	git := slices.Contains([]string{"github", "gitlab", "git"}, e.SourceType)
	if e.SourceType == "local" || webAddress.MatchString(e.SourceURL) || git && sshAddress.MatchString(e.SourceURL) {
		o.From = e.SourceURL
	}
	// zsh can expand a ~ anywhere in a word
	if !git || o.From == "" || strings.Contains(o.From, "~") || e.Ref != "" && !gitRef.MatchString(e.Ref) {
		return o
	}
	at, ok := strings.CutSuffix("/"+e.SkillPath, "/SKILL.md")
	if !ok {
		return o
	}
	c := components.Candidate{Type: components.Skill, Name: dir, Path: "."}
	if at != "" {
		c.Path = at[1:]
		c.Name = path.Base(c.Path)
	}
	if components.CheckPick(c) != nil {
		return o
	}
	o.URL, o.Ref, o.Path = e.SourceURL, e.Ref, c.Path
	return o
}

// componentAs finds the config's component of type t that installs as name.
func (s *Session) componentAs(t components.Type, name string) (components.Component, bool) {
	i := slices.IndexFunc(s.resolved, func(c components.Component) bool { return c.Type == t && c.Installed == name })
	if i < 0 {
		return components.Component{}, false
	}
	return s.resolved[i], true
}

// vendoredFrom finds the config's skill that comes from o. It can have
// another name than npx skills gave it: that takes the name in SKILL.md,
// and DotCrate the name of the directory in the repository.
func (s *Session) vendoredFrom(o NpxOrigin) (components.Component, bool) {
	if o.URL == "" {
		return components.Component{}, false
	}
	for _, e := range s.sources {
		if repoKey(e.URL) != repoKey(o.URL) {
			continue
		}
		origin := s.vendoredAs(e.URL, components.Candidate{Type: components.Skill, Path: o.Path})
		name := path.Base(o.Path)
		if o.Path == "." {
			name = path.Base(e.ContentPath)
		}
		i := slices.IndexFunc(s.resolved, func(c components.Component) bool {
			return c.Type == components.Skill && c.Origin == origin && c.Name == name
		})
		if origin != "" && i >= 0 {
			return s.resolved[i], true
		}
	}
	return components.Component{}, false
}

// repoKey is equal for the ways to write one repository's address that
// npx skills and people use.
func repoKey(url string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimRight(url, "/"), ".git"))
}

// sourcesOf groups the skills to add by the repository to add them from.
func sourcesOf(origins []NpxOrigin) []ImportSource {
	bySource := map[[2]string][]string{}
	for _, o := range origins {
		if key := [2]string{o.URL, o.Ref}; !slices.Contains(bySource[key], o.Path) {
			bySource[key] = append(bySource[key], o.Path)
		}
	}
	var out []ImportSource
	for _, key := range slices.SortedFunc(maps.Keys(bySource), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		out = append(out, ImportSource{URL: key[0], Ref: key[1], Paths: slices.Sorted(slices.Values(bySource[key]))})
	}
	return out
}
