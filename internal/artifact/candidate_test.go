package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func candidateInput(t *testing.T) (Input, CandidateKey) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "app.tar")
	if err := os.WriteFile(src, []byte("image bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := Input{
		Manifest: Manifest{Project: "api", Version: "1.4.0", Channel: "", Tag: "v1.4.0", BaseCommit: "abc123", Branch: "main",
			BuildProvider: "docker-compose", CreatedAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), Images: []string{"reg/api:1.4.0"}},
		Notes: "notes", ChangelogSection: "## 1.4.0\n",
		Outputs:      []OutputSource{{Path: "app.tar", Kind: KindImageTar, From: src}},
		ReleaseFiles: []ReleaseFileSource{{Path: "CHANGELOG.md", Content: []byte("changelog")}},
	}
	key := CandidateKey{Project: "api", Version: "1.4.0", Tag: "v1.4.0", Branch: "main", BaseCommit: "abc123", ConfigSHA256: "cfg"}
	return in, key
}

func TestCandidate_PromotedWhenItsKeyMatches(t *testing.T) {
	repo := t.TempDir()
	in, key := candidateInput(t)
	cand, err := WriteCandidate(repo, in, key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(cand, Root(repo)) {
		t.Errorf("the candidate %s is among the artifacts: deploy would pick it", cand)
	}
	dir, reason, err := PromoteCandidate(repo, key, in.Manifest.CreatedAt.Add(time.Hour), CandidateMaxAge, false)
	if err != nil || reason != "" || dir != Dir(repo, "api", "1.4.0") {
		t.Fatalf("dir %q, reason %q, err %v", dir, reason, err)
	}
	m, err := Verify(dir)
	if err != nil || m.BaseCommit != "abc123" || len(m.Outputs) != 1 {
		t.Fatalf("promoted artifact: %+v, %v", m, err)
	}
	if _, err := os.Lstat(cand); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the candidate is still there: %v", err)
	}
}

func TestCandidate_NotReusedWhenAnythingDiffers(t *testing.T) {
	cases := map[string]func(k *CandidateKey, now *time.Time, cand string){
		"origin moved":        func(k *CandidateKey, _ *time.Time, _ string) { k.BaseCommit = "def456" },
		"release.yaml edited": func(k *CandidateKey, _ *time.Time, _ string) { k.ConfigSHA256 = "other" },
		"another tag":         func(k *CandidateKey, _ *time.Time, _ string) { k.Tag = "v1.4.0-rc.1" },
		"another branch":      func(k *CandidateKey, _ *time.Time, _ string) { k.Branch = "develop" },
		"too old":             func(_ *CandidateKey, now *time.Time, _ string) { *now = now.Add(CandidateMaxAge) },
		"tampered output": func(_ *CandidateKey, _ *time.Time, cand string) {
			os.WriteFile(filepath.Join(cand, "outputs", "app.tar"), []byte("other bytes"), 0o644)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			in, key := candidateInput(t)
			cand, err := WriteCandidate(repo, in, key)
			if err != nil {
				t.Fatal(err)
			}
			now := in.Manifest.CreatedAt.Add(time.Minute)
			change(&key, &now, cand)
			dir, reason, err := PromoteCandidate(repo, key, now, CandidateMaxAge, false)
			if err != nil || dir != "" || reason == "" {
				t.Errorf("dir %q, reason %q, err %v", dir, reason, err)
			}
			if _, err := os.Lstat(Dir(repo, "api", "1.4.0")); !errors.Is(err, os.ErrNotExist) {
				t.Error("an artifact was written")
			}
		})
	}
}

func TestCandidate_NoneIsNotAnError(t *testing.T) {
	_, key := candidateInput(t)
	dir, reason, err := PromoteCandidate(t.TempDir(), key, time.Now(), CandidateMaxAge, false)
	if err != nil || dir != "" || !strings.Contains(reason, "no dry run") {
		t.Errorf("dir %q, reason %q, err %v", dir, reason, err)
	}
}

func TestCandidate_KeepsAnExistingArtifactWithoutForce(t *testing.T) {
	repo := t.TempDir()
	in, key := candidateInput(t)
	if _, err := Write(repo, in, false); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteCandidate(repo, in, key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PromoteCandidate(repo, key, in.Manifest.CreatedAt, CandidateMaxAge, false); !errors.Is(err, ErrExists) {
		t.Errorf("err %v, want ErrExists", err)
	}
}
