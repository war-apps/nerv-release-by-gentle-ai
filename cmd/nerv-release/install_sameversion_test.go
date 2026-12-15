package main

import (
	"bytes"
	"strings"
	"testing"
)

const sameVersionPrompt = "is already installed. Change the configuration? [y/N]: "

// reinstall installs nerv-release once without configuring, then runs
// install again on the same home (the same version is now installed).
func reinstall(t *testing.T, answers string) string {
	t.Helper()
	opts := fakeInstallOptions(t, true, "")
	var first, firstErr bytes.Buffer
	if code := runInstall([]string{"--no-configure"}, &first, &firstErr, opts); code != 0 {
		t.Fatalf("first install code = %d, stderr = %q", code, firstErr.String())
	}

	opts.Stdin = strings.NewReader(answers)
	var stdout, stderr bytes.Buffer
	if code := runInstall(nil, &stdout, &stderr, opts); code != 0 {
		t.Fatalf("second install code = %d, stderr = %q, stdout = %q", code, stderr.String(), stdout.String())
	}
	return stdout.String()
}

func TestRunInstall_SameVersion_DefaultAnswer_KeepsConfiguration(t *testing.T) {
	// The Infisical activation prompt -> no, then the same-version prompt.
	out := reinstall(t, "\n\n")

	if !strings.Contains(out, "nerv-release ") || !strings.Contains(out, sameVersionPrompt) {
		t.Errorf("stdout = %q, want the same-version prompt", out)
	}
	if strings.Contains(out, "Run nerv-release configure now?") {
		t.Error("the same-version prompt must replace the regular configure offer")
	}
	if strings.Contains(out, "nerv-release configuration") {
		t.Error("the default No must never run the wizard")
	}
}

func TestRunInstall_SameVersion_Yes_RunsWizard(t *testing.T) {
	// Activation -> no, y, then "Configure ssh-compose?" -> n, so the
	// wizard ends unchanged.
	out := reinstall(t, "\ny\nn\n")

	if !strings.Contains(out, sameVersionPrompt) {
		t.Errorf("stdout = %q, want the same-version prompt", out)
	}
	if !strings.Contains(out, "nerv-release configuration") {
		t.Errorf("stdout = %q, want the wizard banner after y", out)
	}
}

func TestRunInstall_FirstInstall_KeepsRegularOffer(t *testing.T) {
	opts := fakeInstallOptions(t, true, "\nn\n")
	var stdout, stderr bytes.Buffer
	if code := runInstall(nil, &stdout, &stderr, opts); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Run nerv-release configure now? [Y/n]: ") {
		t.Errorf("stdout = %q, want the regular configure offer", stdout.String())
	}
	if strings.Contains(stdout.String(), sameVersionPrompt) {
		t.Error("a first install must not show the same-version prompt")
	}
}
