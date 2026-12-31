package main

import "cmp"

// help is what dotcrate --help says about a verb in one line, and dotcrate
// <verb> --help in full.
type help struct {
	about string
	forms []line // how to type it
	flags []line
	alone string // about, when that needs the lines around it in the overview
}

type line struct{ typed, does string }

var helps = map[string]help{
	"init": {"create an empty config", []line{
		{"dotcrate init", "in ~/.config/dotcrate, or where DOTCRATE_CONFIG says"},
		{"dotcrate init <directory>", "in another directory"},
	}, nil, ""},
	"import": {"copy in what your runtimes already have", []line{
		{"dotcrate import", "list what there is"},
		{"dotcrate import skills/tdd", "show what an import of it does, write nothing"},
		{"dotcrate import skills/tdd --apply <ID>", "do it, with the ID that the preview gives"},
	}, []line{
		{"--from <runtime>", "whose copy to take, when they differ; common is ~/.agents/skills"},
	}, ""},
	"add": {"take components from a git repository", []line{
		{"dotcrate add", "list your sources"},
		{"dotcrate add <git-url>", "list what it holds, or pick from it on a terminal"},
		{"dotcrate add <source>", "the same for a source that you have"},
		{"dotcrate add <git-url> --pick tdd,grill", "take these two"},
	}, []line{
		{"--ref <ref>", "a branch, tag or commit, instead of the default branch"},
		{"--name <name>", "what to call the source"},
	}, ""},
	"review": {"read and approve them", []line{
		{"dotcrate review", "every borrowed component that waits for you"},
		{"dotcrate review skills/tdd", "only this one"},
	}, nil, "read borrowed components and approve them"},
	"update": {"get newer versions", []line{
		{"dotcrate update", "from every source"},
		{"dotcrate update <source>", "from one"},
	}, []line{
		{"--ref <ref>", "follow another branch or tag of the source from now on"},
		{"--note <reason>", "keep your reason in the history"},
	}, "get newer versions of what you borrowed"},
	"history": {"what changed in each source, and why", []line{
		{"dotcrate history", "every source"},
		{"dotcrate history <source>", "one"},
	}, nil, ""},
	"status": {"what needs attention, and what is installed where", []line{
		{"dotcrate status", ""},
	}, []line{
		{"--strict", "exit 1 when something needs attention, for scripts"},
		{"--runtimes", "whether your runtimes read what is installed"},
	}, ""},
	"check": {"find problems in the config", []line{
		{"dotcrate check", "exit 1 when there is an error"},
	}, nil, ""},
	"install": {"write the config to your runtimes", []line{
		{"dotcrate install", ""},
	}, []line{
		{"--dry-run", "show what would change, write nothing"},
		{"--dry-run -v", "with the whole plan first, for scripts"},
	}, ""},
	"uninstall": {"remove what DotCrate placed", []line{
		{"dotcrate uninstall", "your config stays, and so does what you edited"},
	}, nil, "remove what DotCrate manages in your runtimes"},
	"tui": {"all of this in one screen", []line{
		{"dotcrate", "opens it on a terminal"},
		{"dotcrate tui", "opens it, or says why it cannot"},
	}, nil, ""},
}

// overview is dotcrate --help.
func overview() screen {
	s := screen{
		head: bold("One config of skills, agent definitions and hooks, for every runtime you use"),
		next: []hint{{"dotcrate <command> --help", "flags and examples"}, {"dotcrate", helps["tui"].about}},
	}
	var out []text
	for _, g := range []struct {
		name  string
		verbs []string
	}{
		{"Set up", []string{"init", "import"}},
		{"Borrow", []string{"add", "review", "update", "history"}},
		{"Install", []string{"status", "check", "install", "uninstall"}},
	} {
		for i, v := range g.verbs {
			name := text("")
			if i == 0 {
				name = dim(g.name)
			}
			out = append(out, "  "+pad(name, 10)+pad(accent(v), 12)+plain(helps[v].about))
		}
	}
	s.add(out...)
	return s
}

// helpFor is dotcrate <verb> --help.
func helpFor(verb string) screen {
	h := helps[verb]
	s := screen{head: bold("dotcrate "+verb) + plain(", "+cmp.Or(h.alone, h.about))}
	s.add(helpLines(h.forms, accent)...)
	if verb != "tui" {
		h.flags = append(h.flags[:len(h.flags):len(h.flags)], line{"-v, --verbose", "add every file, path and reason"})
		s.add(helpLines(h.flags, plain)...)
	}
	return s
}

func helpLines(ls []line, typed func(string) text) []text {
	w := 0
	for _, l := range ls {
		w = max(w, width(plain(l.typed)))
	}
	var out []text
	for _, l := range ls {
		line := "  " + typed(l.typed)
		if l.does != "" {
			line = pad(line, w+5) + plain(l.does)
		}
		out = append(out, line)
	}
	return out
}
