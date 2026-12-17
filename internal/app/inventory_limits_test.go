package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/dboeter/dotcrate/internal/vet"
)

// sparse makes a file of size bytes that takes no disk space. Windows
// allocates it, so it skips there.
func sparse(t *testing.T, p string, size int64) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("a truncated file is not sparse on Windows and would fill the disk")
	}
	write(t, p, "")
	if err := os.Truncate(p, size); err != nil {
		t.Fatal(err)
	}
}

// allocated is how many bytes fn allocates in total, freed or not.
func allocated(fn func()) uint64 {
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	fn()
	goruntime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A large file is hashed without being held in memory, whether it lies
// in a component or is an instruction or settings file.
func TestInventoryReadsLargeFilesInBoundedMemory(t *testing.T) {
	home := t.TempDir()
	const size = 256 << 20
	at := func(p string) string { return filepath.Join(home, ".claude", filepath.FromSlash(p)) }
	write(t, at("skills/x/SKILL.md"), "a")
	sparse(t, at("skills/x/model.bin"), size)
	sparse(t, at("CLAUDE.md"), size)
	sparse(t, at("settings.json"), size)
	var v InventoryView
	var err error
	if n := allocated(func() { v, err = Inventory(context.Background(), home) }); err != nil || n > 8<<20 {
		t.Fatalf("allocated %d MiB, err %v; want under 8 MiB", n>>20, err)
	}
	rt := runtimeOf(t, v, "claude")
	x := itemNamed(t, locationAt(t, rt, at("skills")), "x")
	want(t, x, FoundOK, OwnerUnmanaged)
	if len(x.Files) != 2 || x.Files[1].Size != size {
		t.Errorf("files = %+v", x.Files)
	}
	want(t, itemNamed(t, locationAt(t, rt, at("CLAUDE.md")), "CLAUDE.md"), FoundOK, OwnerUnmanaged)
	want(t, itemNamed(t, locationAt(t, rt, at("settings.json")), "settings.json"), FoundTooLarge, OwnerUnmanaged)
}

// Ending the context stops the read of a file that would take minutes.
func TestInventoryStopsInsideALargeFile(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".claude", "skills", "x", "SKILL.md"), "a")
	sparse(t, filepath.Join(home, ".claude", "skills", "x", "model.bin"), 1<<40)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	var err error
	n := allocated(func() { _, err = Inventory(ctx, home) })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second || n > 8<<20 {
		t.Errorf("took %v and allocated %d MiB", d, n>>20)
	}
}

// The streamed digest is the one the approval ledger uses, in the byte
// order of whole paths: "ref-b" sorts before "ref/a".
func TestInventoryDigestIsTheApprovalDigest(t *testing.T) {
	home := t.TempDir()
	files := map[string][]byte{"SKILL.md": []byte("s"), "ref/a": []byte("1"), "ref-b": []byte("2"), "ref.c": nil,
		"big": []byte(strings.Repeat("0123456789", 20_000))}
	for p, data := range files {
		write(t, filepath.Join(home, ".claude", "skills", "x", filepath.FromSlash(p)), string(data))
	}
	dir := filepath.Join(home, ".claude", "skills")
	x := itemNamed(t, locationAt(t, runtimeOf(t, inventory(t, home), "claude"), dir), "x")
	if x.Digest != vet.DigestFiles(files) {
		t.Errorf("digest = %s, want %s", x.Digest, vet.DigestFiles(files))
	}
}

// Over each limit the inventory says so, gives no digest and goes on.
func TestInventoryReportsWhatIsOverALimit(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "skills")
	fill := func(name string, n int) {
		write(t, filepath.Join(dir, name, "SKILL.md"), "s")
		for i := range n - 2 {
			write(t, filepath.Join(dir, name, "sub", fmt.Sprint(i)), "x")
		}
	}
	fill("a", 5)
	fill("b", 6)
	fill("c", 5)
	fill("d", 5)
	for i := range 5 {
		write(t, filepath.Join(home, ".claude", "agents", fmt.Sprint(i)+".md"), "x")
	}
	write(t, filepath.Join(home, ".claude", "settings.json"), `{"k": "0123456789"}`)
	write(t, filepath.Join(home, ".codex", "config.toml"), "k = 12\n")
	limits := inventoryLimits{settings: 10, toml: 5, location: 4, component: 5, total: 12}
	v, err := inventoryWithin(context.Background(), home, limits)
	if err != nil {
		t.Fatal(err)
	}
	rt := runtimeOf(t, v, "claude")
	skills := locationAt(t, rt, dir)
	want(t, itemNamed(t, skills, "a"), FoundOK, OwnerUnmanaged)
	want(t, itemNamed(t, skills, "b"), FoundTooLarge, OwnerUnmanaged) // over the component limit
	want(t, itemNamed(t, skills, "c"), FoundOK, OwnerUnmanaged)       // b did not use up the total
	want(t, itemNamed(t, skills, "d"), FoundTooLarge, OwnerUnmanaged) // over the total
	if r := itemNamed(t, skills, "d").Reason; !strings.Contains(r, "12") {
		t.Errorf("reason = %q, want the total named", r)
	}
	if l := locationAt(t, rt, filepath.Join(home, ".claude", "agents")); l.State != FoundTooLarge || l.Reason == "" || len(l.Items) != 0 {
		t.Errorf("agents = %+v", l)
	}
	want(t, itemNamed(t, locationAt(t, rt, filepath.Join(home, ".claude", "settings.json")), "settings.json"), FoundTooLarge, OwnerUnmanaged)
	want(t, itemNamed(t, locationAt(t, runtimeOf(t, v, "codex"), filepath.Join(home, ".codex", "config.toml")), "config.toml"), FoundTooLarge, OwnerUnmanaged)
}

// Hostile settings just under the size limit stay cheap to parse.
func TestInventoryParsesHostileSettingsInBoundedMemory(t *testing.T) {
	const size, tomlSize = 1<<20 - 100, 256<<10 - 100
	for name, c := range map[string]struct{ path, body string }{
		"json numbers": {".claude/settings.json", `{"k":[` + strings.Repeat("1,", size/2) + `1]}`},
		"json nesting": {".claude/settings.json", `{"k":` + strings.Repeat("[", size)},
		"toml numbers": {".codex/config.toml", "k=[" + strings.Repeat("1,", tomlSize/2) + "]"},
		"toml nesting": {".codex/config.toml", "k=" + strings.Repeat("[", tomlSize)},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			write(t, filepath.Join(home, filepath.FromSlash(c.path)), c.body)
			n := allocated(func() { _, _ = Inventory(context.Background(), home) })
			t.Logf("allocated %d MiB", n>>20)
			if n > 512<<20 {
				t.Errorf("allocated %d MiB", n>>20)
			}
		})
	}
}

// A SKILL.md that is itself a directory does not make a skill.
func TestInventoryNeedsARegularMainFile(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".claude", "skills", "x", "SKILL.md", "a.txt"), "a")
	skills := locationAt(t, runtimeOf(t, inventory(t, home), "claude"), filepath.Join(home, ".claude", "skills"))
	want(t, itemNamed(t, skills, "x"), FoundUnsupported, OwnerUnmanaged)
}

// A settings or registration file whose DotCrate keys were deleted is
// uncertain, as a component with a deleted file is.
func TestInventorySettingsWithDeletedKeysAreUncertain(t *testing.T) {
	home := installEverything(t, "codex", layouts["codex"])
	for p, body := range map[string]string{"config.toml": "model = \"x\"\n", "hooks.json": `{"hooks":{"PreToolUse":[]}}`} {
		write(t, filepath.Join(home, ".codex", p), body)
		it := itemNamed(t, locationAt(t, runtimeOf(t, inventory(t, home), "codex"), filepath.Join(home, ".codex", p)), p)
		want(t, it, FoundOK, OwnerUncertain)
		if !strings.Contains(it.OwnershipReason, "gone") {
			t.Errorf("%s reason = %q", p, it.OwnershipReason)
		}
	}
}

// The reason a settings file does not parse never quotes its content.
func TestInventoryParseErrorsQuoteNoContent(t *testing.T) {
	for path, bodies := range map[string][]string{
		".codex/config.toml": {"k = SEKRET\n", "k = \"SEKRET\n", "k = \"a\" SEKRET\n", "SEKRET\n", "k = \"\\SEKRET\"\n", "k = 12SEKRET\n",
			"k=1\nk=\"SEKRET\"\n", "k = 2020-99-99SEKRET\n", "k = 0xSEKRET\n", "k = 8641975320864197532\n", "k = 86419753208641975320\n", "k = 8.641975320e864197532\n"},
		".claude/settings.json": {"", `{"a":SEKRET}`, `{"a":"\SEKRET"}`, `["SEKRET"]`, `{"a":1} SEKRET`},
	} {
		for _, body := range bodies {
			home := t.TempDir()
			p := filepath.Join(home, filepath.FromSlash(path))
			write(t, p, body)
			for _, rt := range inventory(t, home).Runtimes {
				for _, l := range rt.Locations {
					if l.Path != p {
						continue
					}
					if r := l.Items[0].Reason; strings.Contains(r, "SEKRET") || strings.Contains(r, "864197532") {
						t.Errorf("%q: reason quotes the content: %s", body, r)
					}
				}
			}
		}
	}
}
