package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/artifact"
)

// hooklessProject is a bash project without hooks whose build stage
// appends "build" to marker; with readsDryRun it appends "build dry=<flag>",
// reading NERV_RELEASE_DRY_RUN.
func hooklessProject(name, marker string, readsDryRun bool) string {
	line := func(what string) string {
		if readsDryRun {
			what += " dry=$NERV_RELEASE_DRY_RUN"
		}
		return `{ run: 'echo "` + what + `" >> "` + filepath.ToSlash(marker) + `"' }`
	}
	return "    - name: " + name + "\n      path: .\n      build: bash\n      stages:\n        build: " + line("build") + "\n" +
		`        package: { run: 'echo "$NERV_RELEASE_VERSION" > "$NERV_RELEASE_OUTPUTS_DIR/` + name + `.txt"' }` + "\n"
}

// reuse-dry-run-build S1-S3: a real build reuses the dry run's build of the
// same origin commit, version and release.yaml instead of running the
// pipeline again; a moved origin or --rebuild builds again.
func TestIntegration_ReleaseReusesTheDryRunBuild(t *testing.T) {
	requireReleaseToolchain(t)
	releaseEnv(t)
	marker := filepath.Join(t.TempDir(), "marker.log")
	origin, work := newReleaseRepos(t)
	work.write(".ai-workflow/release.yaml", "release:\n  projects:\n"+hooklessProject("widgets", marker, false))
	work.commit("chore: init", "a.txt")
	work.git("tag", "v1.0.0")
	work.commit("feat: add gadgets", "b.txt")
	work.git("push", "-q", "origin", "main", "--tags")

	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--dry-run"); code != 0 {
		t.Fatalf("dry run: exit %d\n%s", code, stderr)
	}
	if _, err := os.Stat(artifact.Root(work.dir)); !os.IsNotExist(err) {
		t.Errorf("the dry run wrote an artifact: %v", err)
	}
	if status := work.git("status", "--porcelain"); status != "" {
		t.Errorf("the dry run's build dirtied the checkout: %q", status)
	}
	os.Remove(marker)

	code, stdout, stderr := runReleaseCommand(t, "--cwd", work.dir, "--yes", "--expect", "widgets=1.1.0", "--json")
	if code != 0 {
		t.Fatalf("release: exit %d\n%s", code, stderr)
	}
	if got := readMarker(t, marker); got != nil {
		t.Errorf("the pipeline ran again: %q", got)
	}
	if !strings.Contains(stdout, `"reused":true`) || !strings.Contains(stderr, "reused the dry run's build") {
		t.Errorf("stdout %s\nstderr %s", stdout, stderr)
	}
	m, _ := readArtifact(t, work, "widgets", "1.1.0")
	if m.BaseCommit != origin.git("rev-parse", "main") || len(m.Outputs) != 1 {
		t.Errorf("manifest %+v", m)
	}

	// --rebuild runs the pipeline even with a fresh dry run build.
	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--dry-run"); code != 0 {
		t.Fatalf("second dry run: exit %d\n%s", code, stderr)
	}
	os.Remove(marker)
	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--yes", "--force", "--rebuild"); code != 0 {
		t.Fatalf("--rebuild: exit %d\n%s", code, stderr)
	}
	if got := readMarker(t, marker); len(got) != 1 || got[0] != "build" {
		t.Errorf("--rebuild marker %q", got)
	}

	// Origin moved since the dry run: built again, and the reason is said.
	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--dry-run"); code != 0 {
		t.Fatalf("third dry run: exit %d\n%s", code, stderr)
	}
	work.commit("fix: tweak", "c.txt")
	work.git("push", "-q", "origin", "main")
	os.Remove(marker)
	code, _, stderr = runReleaseCommand(t, "--cwd", work.dir, "--yes", "--force")
	if code != 0 || !strings.Contains(stderr, "not reusing the dry run's build: the dry run built origin commit") {
		t.Fatalf("moved origin: exit %d\n%s", code, stderr)
	}
	if got := readMarker(t, marker); len(got) != 1 || got[0] != "build" {
		t.Errorf("moved origin marker %q", got)
	}
}

// A stage that reads NERV_RELEASE_DRY_RUN may build something else in the
// dry run: such a project is never reused.
func TestIntegration_ReleaseDoesNotReuseAStageThatReadsDryRun(t *testing.T) {
	requireReleaseToolchain(t)
	releaseEnv(t)
	marker := filepath.Join(t.TempDir(), "marker.log")
	_, work := newReleaseRepos(t)
	work.write(".ai-workflow/release.yaml", "release:\n  projects:\n"+hooklessProject("widgets", marker, true))
	work.commit("chore: init", "a.txt")
	work.git("tag", "v1.0.0")
	work.commit("feat: add gadgets", "b.txt")
	work.git("push", "-q", "origin", "main", "--tags")

	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--dry-run"); code != 0 {
		t.Fatalf("dry run: exit %d\n%s", code, stderr)
	}
	if _, err := os.Stat(artifact.CandidateRoot(work.dir)); !os.IsNotExist(err) {
		t.Errorf("a build was kept for reuse: %v", err)
	}
	os.Remove(marker)
	if code, _, stderr := runReleaseCommand(t, "--cwd", work.dir, "--yes"); code != 0 {
		t.Fatalf("release: exit %d\n%s", code, stderr)
	}
	if got := readMarker(t, marker); len(got) != 1 || got[0] != "build dry=false" {
		t.Errorf("marker %q: the pipeline did not run again", got)
	}
}
