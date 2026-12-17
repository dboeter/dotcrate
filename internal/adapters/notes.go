package adapters

import (
	"bytes"
	"os"
)

// An install note tells the user about a step dotcrate cannot take itself, when
// the file it names changed during an install. Uninstall prints none: a
// removed hook needs no step. The adapter owns the path, so core and the
// CLI stay free of runtime paths.
type installNote struct {
	path    func(home string) string
	message string
}

var installNotes []installNote

func registerInstallNote(path func(home string) string, message string) {
	installNotes = append(installNotes, installNote{path, message})
}

// InstallNotes reads each noted file now. The returned function reports,
// as "NOTE <path> <message>" lines, the notes whose file differs since.
// A file that is missing both times has not changed.
func InstallNotes(home string) func() []string {
	before := make([][]byte, len(installNotes))
	for i, n := range installNotes {
		before[i], _ = os.ReadFile(n.path(home))
	}
	return func() []string {
		var out []string
		for i, n := range installNotes {
			p := n.path(home)
			after, _ := os.ReadFile(p)
			if !bytes.Equal(before[i], after) {
				out = append(out, "NOTE "+p+" "+n.message)
			}
		}
		return out
	}
}
