package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

// flags are the arguments of one verb. Every verb takes -v.
type flags struct {
	*flag.FlagSet
	verbose bool
}

func newFlags(verb string) *flags {
	f := &flags{FlagSet: flag.NewFlagSet(verb, flag.ContinueOnError)}
	f.SetOutput(io.Discard)
	f.BoolVar(&f.verbose, "v", false, "")
	f.BoolVar(&f.verbose, "verbose", false, "")
	return f
}

// parse returns the arguments that are no flags, at most one. A flag may
// come before or after it. takes says what the argument is, as "one source";
// it is empty for a verb without one.
func (f *flags) parse(args []string, takes string) (string, error) {
	var rest []string
	for len(args) > 0 {
		if err := f.Parse(args); err != nil {
			return "", f.wrong(err)
		}
		if f.NArg() == 0 {
			break
		}
		rest = append(rest, f.Arg(0))
		args = f.Args()[1:]
	}
	empty := ""
	f.Visit(func(fl *flag.Flag) {
		if fl.Value.String() == "" {
			empty = fl.Name
		}
	})
	switch {
	case empty != "":
		return "", f.misuse("--" + empty + " needs a value")
	case len(rest) > 0 && takes == "":
		return "", f.misuse(fmt.Sprintf("dotcrate %s takes no %q", f.Name(), rest[0]))
	case len(rest) > 1:
		return "", f.misuse("dotcrate " + f.Name() + " takes " + takes)
	case len(rest) == 1:
		return rest[0], nil
	}
	return "", nil
}

// wrong words an error of the flag package.
func (f *flags) wrong(err error) error {
	if name, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -"); ok {
		return f.misuse(dashes(name) + " is not a flag of dotcrate " + f.Name())
	}
	if name, ok := strings.CutPrefix(err.Error(), "flag needs an argument: -"); ok {
		return f.misuse(dashes(name) + " needs a value")
	}
	if err == flag.ErrHelp {
		return err
	}
	return f.misuse(err.Error())
}

func dashes(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}

func (f *flags) misuse(words string) error {
	return misuse(words, hint{"dotcrate " + f.Name() + " --help", ""})
}
