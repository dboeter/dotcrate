package manifest

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// vendir cleans the paths of sources.yml with filepath.Clean and compares
// them as text with the paths in the lock and with -d. On Windows that
// makes them acme\skills, and vendir writes them so. A lock that holds
// one form is then unknown to vendir on the other system. DotCrate keeps
// the lock with slashes everywhere, gives vendir the form of the system
// it runs on (NativeLock), and puts the slashes back (PortableLock).

// PortableLock returns lock file bytes with slashes in every path. Only
// those characters change, so vendir's lock is the same file on every
// platform. Bytes without a backslash in a path come back as they are.
func PortableLock(data []byte) ([]byte, error) { return lockWithSeparator(data, '/') }

// NativeLock returns lock file bytes with sep, the path separator of the
// system that vendir runs on, in every path.
func NativeLock(data []byte, sep rune) ([]byte, error) { return lockWithSeparator(data, sep) }

// portablePath is the slash form of a path that vendir wrote.
func portablePath(p string) string { return strings.ReplaceAll(p, `\`, "/") }

func lockWithSeparator(data []byte, sep rune) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", lockLabel, err)
	}
	if len(doc.Content) == 0 {
		return data, nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	inPlace, changed := true, false
	set := func(n *yaml.Node) {
		if n == nil || n.Kind != yaml.ScalarNode {
			return
		}
		next := strings.ReplaceAll(portablePath(n.Value), "/", string(sep))
		if next == n.Value {
			return
		}
		changed = true
		inPlace = inPlace && replaceAt(lines, n, next)
		n.Value = next
	}
	for _, dir := range seqItems(mapValue(doc.Content[0], "directories")) {
		set(mapValue(dir, "path"))
		for _, c := range seqItems(mapValue(dir, "contents")) {
			set(mapValue(c, "path"))
		}
	}
	switch {
	case !changed:
		return data, nil
	case inPlace:
		return []byte(strings.Join(lines, "")), nil
	}
	return encode(&doc) // a path in double quotes, which escape a backslash
}

// replaceAt writes next over the text of n, and reports false when that
// text is not n's value as it stands.
func replaceAt(lines []string, n *yaml.Node, next string) bool {
	if n.Style&yaml.DoubleQuotedStyle != 0 || n.Line < 1 || n.Line > len(lines) {
		return false
	}
	line, at := lines[n.Line-1], 0
	for range n.Column - 1 { // yaml counts characters
		_, size := utf8.DecodeRuneInString(line[at:])
		at += size
	}
	if n.Style&yaml.SingleQuotedStyle != 0 {
		at++
	}
	if at > len(line) || !strings.HasPrefix(line[at:], n.Value) {
		return false
	}
	lines[n.Line-1] = line[:at] + next + line[at+len(n.Value):]
	return true
}
