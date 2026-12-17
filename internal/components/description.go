package components

import (
	"bytes"
	"strings"

	"gopkg.in/yaml.v3"
)

// Description is a component file's frontmatter description and the
// lines of the file it stands on, 1-based: First holds the key, Last is
// the last line before the next key or the closing delimiter.
type Description struct {
	Text        string
	First, Last int
}

// DescriptionOf reads the description from a SKILL.md, a HOOK.md or an
// agent definition. ok is false when the frontmatter does not parse or
// holds no description string.
func DescriptionOf(data []byte) (d Description, ok bool) {
	fm, err := ParseFrontmatter(data)
	if err != nil {
		return Description{}, false
	}
	if d.Text, ok = fm["description"].(string); !ok {
		return Description{}, false
	}
	// ParseFrontmatter accepted the delimiters, so both cuts succeed.
	text := string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	body, _, _ := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(body), &doc); err != nil || len(doc.Content) == 0 {
		return Description{}, false
	}
	pairs := doc.Content[0].Content
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i].Value != "description" {
			continue
		}
		// line n of the body is line n+1 of the file
		d.First, d.Last = pairs[i].Line+1, strings.Count(body, "\n")+2
		if i+2 < len(pairs) {
			// keys of a flow mapping can share a line
			d.Last = max(d.First, pairs[i+2].Line)
		}
		return d, true
	}
	return Description{}, false // the key came from a YAML merge
}
