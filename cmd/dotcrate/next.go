package main

import (
	"github.com/dboeter/dotcrate/internal/app"
	"github.com/dboeter/dotcrate/internal/textfmt"
)

// initNext is what follows dotcrate init: the new config is empty, so the
// facade has nothing to report yet.
const initNext = "next: add a skill as skills/<name>/SKILL.md, vendor one with dotcrate add <git-url>, or see with dotcrate import which ones you have already"

// nextLine names the command to run after verb (with its argument: the
// source of dotcrate update, or install's --dry-run), read fresh from the config, or is empty when
// nothing needs the operator. It goes to
// stderr so stdout stays the verb's machine-readable output. A config
// that does not load gets no line: the verb's own error says why.
func nextLine(verb, arg, repo, home string) string {
	switch verb {
	case "tui", "import": // import says itself what can follow
		return ""
	case "init":
		return initNext
	}
	s, err := app.Load(repo, home)
	if err != nil {
		return ""
	}
	return nextFor(verb, arg, s.Needs())
}

// printsFindings names the verbs whose output already holds check's
// findings, or an error naming the fix (install's missing lock).
var printsFindings = map[string]bool{"check": true, "install": true, "add": true, "status": true}

// nextFor names the most urgent need's command. It stays silent when
// that need has no command (the verb already failed on it), is the verb
// just run, or is check after a verb that printed the findings: the
// output above already says what is wrong. dotcrate update with a source
// moved one pin, and dotcrate install --dry-run applied nothing, so either
// can still be followed by itself.
func nextFor(verb, arg string, needs []app.Need) string {
	if len(needs) == 0 {
		return ""
	}
	n := needs[0]
	if n.Command == "" || (n.Command == "dotcrate "+verb && arg == "") || (n.Kind == app.NeedCheck && printsFindings[verb]) {
		return ""
	}
	return "next: " + n.Command + " (" + textfmt.EscapeLine(n.Text) + ")"
}
