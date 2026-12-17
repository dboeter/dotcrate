package core

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Secret-shaped destinations: dotcrate distributes shared configuration and
// never writes where runtimes and tools keep credentials, auth tokens,
// caches, sessions or history. Names compare case-insensitively, since
// Windows and macOS file systems do. No runtime is named here (core's
// grep test): the names are generic.
var (
	// secretRoots are entries directly under $HOME that hold secrets.
	secretRoots = []string{
		".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".cache",
		".netrc", ".pgpass", ".git-credentials", ".password-store", ".npmrc", ".pypirc",
	}
	// secretDirs are names that hold secrets or runtime-owned records at
	// any depth, as a directory or as the destination's own name.
	secretDirs = []string{
		"auth", "cache", "caches", ".cache", "credentials", "history",
		"keyrings", "secrets", "session", "sessions",
	}
	// secretFiles are file names, and secretSuffixes file name endings,
	// that hold secrets, session databases or history.
	secretFiles = []string{
		"auth.json", "credentials", "credentials.json", ".credentials.json", "oauth_creds.json",
		"history", "history.json", "history.jsonl", ".netrc", ".env",
		"id_rsa", "id_ecdsa", "id_ed25519",
	}
	secretSuffixes = []string{"_history", ".history", ".sqlite", ".sqlite3", ".db", ".pem", ".key"}
)

// secretShaped returns why dest, under home, is a secret-shaped
// destination, or "" when it is not. A component whose installed name is
// one of these names lands in such a path too; an override renames it.
func secretShaped(home, dest string) string {
	rel, err := filepath.Rel(home, dest)
	if err != nil {
		return ""
	}
	segs := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	last := len(segs) - 1
	if slices.Contains(secretRoots, segs[0]) {
		return fmt.Sprintf("%q under $HOME holds secrets", segs[0])
	}
	for _, s := range segs[:last] {
		if slices.Contains(secretDirs, s) {
			return fmt.Sprintf("directory %q holds credentials, caches, sessions or history", s)
		}
	}
	name := segs[last]
	if slices.Contains(secretDirs, name) {
		return fmt.Sprintf("name %q holds credentials, caches, sessions or history", name)
	}
	if slices.Contains(secretFiles, name) || slices.ContainsFunc(secretSuffixes, func(x string) bool { return strings.HasSuffix(name, x) }) {
		return fmt.Sprintf("file name %q is a credential, session or history file", name)
	}
	return ""
}

// sharedSecret returns why a file must not be copied into a config, or "".
// People share configs, so an import also refuses names that an install
// lets pass: a tool's credential file away from $HOME, and every variant
// of .env but the ones made for sharing.
func sharedSecret(p string) string {
	name := strings.ToLower(path.Base(p))
	if slices.Contains([]string{".npmrc", ".pypirc", ".pgpass", ".git-credentials"}, name) ||
		strings.HasPrefix(name, ".env.") && !slices.Contains([]string{".env.example", ".env.sample", ".env.template"}, name) {
		return fmt.Sprintf("file name %q is one that tools keep credentials in", name)
	}
	return ""
}
