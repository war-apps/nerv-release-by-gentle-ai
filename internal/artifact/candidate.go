package artifact

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// CandidateMaxAge is how long a dry run's build stays reusable.
const CandidateMaxAge = 24 * time.Hour

// CandidateKey is what a dry run's build was made from. A real build
// reuses it only when every field is the same: the same origin commit,
// version, tag, channel and branch, and the same release.yaml.
type CandidateKey struct {
	Project    string `json:"project"`
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	Channel    string `json:"channel"`
	Branch     string `json:"branch"`
	BaseCommit string `json:"base_commit"`
	// ConfigSHA256 is the digest of the repository's release.yaml.
	ConfigSHA256 string `json:"config_sha256"`
}

type candidateRecord struct {
	Key       CandidateKey `json:"key"`
	CreatedAt time.Time    `json:"created_at"`
}

// CandidateRoot is <repoRoot>/.nerv/candidates: outside the artifacts, so
// a dry run's build is never picked as an artifact to deploy.
func CandidateRoot(repoRoot string) string { return filepath.Join(repoRoot, ".nerv", "candidates") }

// CandidateDir is the dry run's build of project's version.
func CandidateDir(repoRoot, project, version string) string {
	return filepath.Join(CandidateRoot(repoRoot), project, version)
}

func candidateRecordPath(repoRoot, project, version string) string {
	return CandidateDir(repoRoot, project, version) + ".key.json"
}

// WriteCandidate writes a dry run's build as a candidate artifact, with
// the key it was built from, replacing an earlier candidate of the same
// version.
func WriteCandidate(repoRoot string, in Input, key CandidateKey) (string, error) {
	m := in.Manifest
	if !projectRe.MatchString(m.Project) || !versionRe.MatchString(m.Version) {
		return "", fmt.Errorf("artifact: candidate %s %s: not a valid name", m.Project, m.Version)
	}
	if err := checkSources(in); err != nil {
		return "", err
	}
	dir := CandidateDir(repoRoot, m.Project, m.Version)
	if err := checkInside(repoRoot, dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	if _, err := ensureRuntimeIgnored(repoRoot); err != nil {
		return "", err
	}
	record := candidateRecordPath(repoRoot, m.Project, m.Version)
	os.Remove(record)
	dir, err := assemble(dir, in, true)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(candidateRecord{Key: key, CreatedAt: m.CreatedAt}, "", "  ")
	if err != nil {
		return "", err
	}
	return dir, os.WriteFile(record, append(data, '\n'), 0o644)
}

// PromoteCandidate moves the dry run's build of key's version into place
// as its artifact when it was made from key, is younger than maxAge and
// still verifies. Otherwise it returns why it was not reused (reason) and
// leaves everything as it was; err is a failure to promote a reusable
// one (an existing artifact without force is ErrExists).
func PromoteCandidate(repoRoot string, key CandidateKey, now time.Time, maxAge time.Duration, force bool) (dir, reason string, err error) {
	path := candidateRecordPath(repoRoot, key.Project, key.Version)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "no dry run build to reuse", nil
	}
	if err != nil {
		return "", "", err
	}
	var rec candidateRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return "", "the dry run build's record is unreadable", nil
	}
	if why := keyDiff(rec.Key, key); why != "" {
		return "", "the dry run built " + why, nil
	}
	if age := now.Sub(rec.CreatedAt); age >= maxAge || age < 0 {
		return "", fmt.Sprintf("the dry run build is older than %s", maxAge), nil
	}
	cand := CandidateDir(repoRoot, key.Project, key.Version)
	if _, err := Verify(cand); err != nil {
		return "", fmt.Sprintf("the dry run build does not verify (%v)", err), nil
	}
	dir = Dir(repoRoot, key.Project, key.Version)
	if err := prepare(repoRoot, filepath.Dir(dir)); err != nil {
		return "", "", err
	}
	if _, err := os.Lstat(dir); err == nil && !force {
		return "", "", fmt.Errorf("%w: %s (pass --force to replace it)", ErrExists, dir)
	}
	if err := swapIn(cand, dir, key.Version, force); err != nil {
		return "", "", err
	}
	os.Remove(path)
	return dir, "", nil
}

// keyDiff names the first field that differs, as "<field> <had>".
func keyDiff(had, want CandidateKey) string {
	switch {
	case had.BaseCommit != want.BaseCommit:
		return "origin commit " + had.BaseCommit + ", origin is now at " + want.BaseCommit
	case had.ConfigSHA256 != want.ConfigSHA256:
		return "another release.yaml"
	case had.Tag != want.Tag, had.Version != want.Version, had.Project != want.Project:
		return "tag " + had.Tag
	case had.Channel != want.Channel:
		return "channel " + had.Channel
	case had.Branch != want.Branch:
		return "branch " + had.Branch
	}
	return ""
}
