package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dboeter/dotcrate/internal/components"
	"github.com/dboeter/dotcrate/internal/core"
)

// guideNames are the runtimes' names in the user guide's table.
var guideNames = map[string]string{
	"antigravity": "Antigravity (agy)",
	"claude":      "Claude Code",
	"codex":       "Codex",
	"freehand":    "Freehand",
	"opencode":    "OpenCode",
	"pi":          "Pi",
}

// The runtime tables in the docs are written by hand. Each cell must say
// what the adapter's destinations say, so a new runtime, a moved path or
// a new component type fails here until both tables follow.
func TestRuntimeTablesMatchTheAdapters(t *testing.T) {
	guide := docTable(t, "guide.md", "## Supported today")
	planning := docTable(t, filepath.Join("architecture", "planning.md"), "### Adapters")
	for _, rt := range Runtimes() {
		d := rt.destinations("~")

		settings := code(d.settings)
		registered := d.hooksFile
		if registered == "" {
			registered = d.settings
		}
		hooks := func(dir string) string {
			return dir + ", registered in " + code(filepath.Base(registered))
		}
		agents := func(dir string) string {
			if d.agentRenderer != "" {
				return dir + ", translated"
			}
			return dir
		}
		guideSettings := settings
		if d.settingsFormat == core.FormatTOML {
			guideSettings += " (TOML)"
		}
		name, ok := guideNames[rt.Name]
		if !ok {
			t.Errorf("runtime %s has no name in guideNames", rt.Name)
			continue
		}
		// as-is agent definitions are shown by directory, as skills are
		guideAgent := ""
		if d.agentRenderer != "" {
			guideAgent = agentPath(d, "<name>")
		}
		checkRow(t, "guide.md", guide, name, []string{
			placed(d, components.Skill, "", "no"),
			wrap(d, components.Agent, agents, placed(d, components.Agent, guideAgent, "no")),
			wrap(d, components.Hook, hooks, placed(d, components.Hook, "", "no")),
			code(d.instructions),
			guideSettings,
		})
		checkRow(t, "planning.md", planning, code(rt.Name), []string{
			placed(d, components.Skill, "<installed>/", "unsupported"),
			placed(d, components.Agent, agentPath(d, "<installed>"), "unsupported"),
			placed(d, components.Hook, "<name>/", "unsupported"),
			code(d.instructions),
			settings,
		})
	}
	for doc, table := range map[string]map[string][]string{"guide.md": guide, "planning.md": planning} {
		for name := range table {
			t.Errorf("%s: row %q is no registered runtime", doc, name)
		}
	}
}

func code(path string) string { return "`" + filepath.ToSlash(path) + "`" }

// agentPath is an agent definition's path under its root.
func agentPath(d destinations, installed string) string {
	if d.agentFile == nil {
		return installed + ".md"
	}
	return filepath.ToSlash(d.agentFile(installed))
}

// placed is the code span for rest under the root of type typ, or none
// when the adapter has no root for it.
func placed(d destinations, typ components.Type, rest, none string) string {
	root, ok := d.roots[typ]
	if !ok {
		return none
	}
	return "`" + filepath.ToSlash(root) + "/" + rest + "`"
}

// wrap applies f to a supported type's cell.
func wrap(d destinations, typ components.Type, f func(string) string, cell string) string {
	if _, ok := d.roots[typ]; !ok {
		return cell
	}
	return f(cell)
}

// checkRow compares a row's cells and removes it from the table. A "no"
// cell may add a reason in parentheses.
func checkRow(t *testing.T, doc string, table map[string][]string, name string, want []string) {
	t.Helper()
	got, ok := table[name]
	if !ok {
		t.Errorf("%s: no row for %s", doc, name)
		return
	}
	delete(table, name)
	if len(got) != len(want) {
		t.Errorf("%s: row %s has %d cells, want %d", doc, name, len(got), len(want))
		return
	}
	columns := []string{"Skills", "Agent definitions", "Hooks", "Instructions", "Settings"}
	for i := range want {
		if got[i] == want[i] || want[i] == "no" && strings.HasPrefix(got[i], "no (") {
			continue
		}
		t.Errorf("%s: row %s, column %s is %q, the adapter says %q", doc, name, columns[i], got[i], want[i])
	}
}

// docTable reads the first table after heading in docs/<doc>, as cells
// keyed by the row's first cell.
func docTable(t *testing.T, doc, heading string) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", doc))
	if err != nil {
		t.Fatal(err)
	}
	text := "\n" + strings.ReplaceAll(string(data), "\r\n", "\n")
	_, section, ok := strings.Cut(text, "\n"+heading+"\n")
	if !ok {
		t.Fatalf("%s has no heading %q", doc, heading)
	}
	var lines []string
	for line := range strings.SplitSeq(section, "\n") {
		if strings.HasPrefix(line, "|") {
			lines = append(lines, line)
		} else if len(lines) > 0 {
			break
		}
	}
	const header = "| Runtime | Skills | Agent definitions | Hooks | Instructions | Settings |"
	if len(lines) < 3 || lines[0] != header {
		t.Fatalf("%s: the first table under %q does not start with %q", doc, heading, header)
	}
	table := map[string][]string{}
	for _, line := range lines[2:] {
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if _, dup := table[cells[0]]; dup {
			t.Errorf("%s: two rows for %s", doc, cells[0])
		}
		table[cells[0]] = cells[1:]
	}
	return table
}
