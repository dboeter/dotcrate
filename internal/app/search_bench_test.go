package app

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// benchCollection writes a generated config of n components: four in
// five are skills with ten files in nested directories, the rest agent
// definitions; a quarter is vendored, from five sources. File sizes run
// from 1 to 15 KiB, 8 on average, plus a 64 KiB binary file in every
// fifth skill. The text is words of a fixed vocabulary, 70 bytes a line,
// and one component holds the word "zyzzyva", in its last file. The
// same n always gives the same files.
func benchCollection(b *testing.B, n int) (repo, home string, files, size int) {
	b.Helper()
	r := rand.New(rand.NewPCG(1, uint64(n)))
	vocabulary := make([]string, 2000)
	for i := range vocabulary {
		w := make([]byte, 3+r.IntN(8))
		for j := range w {
			w[j] = byte('a' + r.IntN(26))
		}
		vocabulary[i] = string(w)
	}
	text := func(bytes int) string {
		var out strings.Builder
		for line := 0; out.Len() < bytes; {
			w := vocabulary[r.IntN(len(vocabulary))]
			if r.IntN(20) == 0 {
				w = "Component"
			}
			out.WriteString(w)
			if line += len(w) + 1; line > 70 {
				out.WriteByte('\n')
				line = 0
			} else {
				out.WriteByte(' ')
			}
		}
		return out.String()
	}
	put := func(path, content string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
		files++
		size += len(content)
	}
	home = b.TempDir()
	repo = filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "install.yml"), []byte("runtimes: {}\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	for i := range n {
		base, name := repo, fmt.Sprintf("item-%04d", i)
		if i%4 == 3 {
			base = filepath.Join(repo, "upstream", fmt.Sprintf("src-%d", i%5))
		}
		head := "---\nname: " + name + "\ndescription: " + strings.ReplaceAll(text(200), "\n", " ") + "\n---\n"
		body := func() string { return text(1<<10 + r.IntN(14<<10)) }
		if i%5 == 4 {
			put(filepath.Join(base, "agents", name+".md"), head+body())
			continue
		}
		dir := filepath.Join(base, "skills", name)
		put(filepath.Join(dir, "SKILL.md"), head+body())
		for f := range 9 {
			content := body()
			if i == n/2 && f == 8 {
				content += "\nzyzzyva\n"
			}
			put(filepath.Join(dir, "docs", fmt.Sprintf("part-%d", f/3), fmt.Sprintf("file-%d.md", f)), content)
		}
		if i%5 == 0 {
			put(filepath.Join(dir, "assets", "image.png"), "\x89PNG\x00"+strings.Repeat("\x00", 64<<10))
		}
	}
	return repo, home, files, size
}

// BenchmarkSearch measures one search as an interface calls it: lock,
// discovery, every file. docs/architecture/facade.md records a run.
func BenchmarkSearch(b *testing.B) {
	for _, n := range []int{40, 400} {
		repo, home, files, size := benchCollection(b, n)
		s, err := Load(repo, home)
		if err != nil {
			b.Fatal(err)
		}
		for _, q := range []struct{ name, query string }{
			{"one-hit", "zyzzyva"}, {"common", "component"}, {"absent", "no such phrase"}, {"absent-non-ascii", "ärgerlich"},
		} {
			b.Run(fmt.Sprintf("components=%d/%s", n, q.name), func(b *testing.B) {
				for b.Loop() {
					v, err := s.Search(context.Background(), q.query)
					if err != nil {
						b.Fatal(err)
					}
					if found := len(v.Hits) > 0; found == strings.HasPrefix(q.name, "absent") {
						b.Fatalf("%d hits", len(v.Hits))
					}
				}
				b.ReportMetric(float64(files), "files")
				b.ReportMetric(float64(size)/(1<<20), "MiB")
			})
		}
	}
}
