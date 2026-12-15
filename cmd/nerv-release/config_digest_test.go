package main

import (
	"bytes"
	"context"
	"testing"
)

// Configuration scopes: the dry run's build is reused only when the
// configuration it was built with is the same, so the digest covers every
// layer, not just the repository file.
func TestConfigDigest_CoversEveryLayer(t *testing.T) {
	w := newScopeWorld(t, true)
	digest := func() string {
		t.Helper()
		var stderr bytes.Buffer
		return configDigest(context.Background(), defaultOptions(), w.repo, &stderr)
	}
	base := digest()
	if base == "" || digest() != base {
		t.Fatalf("digest not stable: %q", base)
	}
	w.write(t, w.local(), "release:\n  build: bash\n")
	local := digest()
	if local == base {
		t.Error("a local change kept the digest")
	}
	w.write(t, w.global(), "release:\n  version: conventional-commits\n")
	if digest() == local {
		t.Error("a global change kept the digest")
	}
}

// The layer warnings reach stderr once, prefixed.
func TestConfigDigest_PrintsWarnings(t *testing.T) {
	w := newScopeWorld(t, true)
	w.write(t, w.repoFile(), "deploy:\n  host: github\n  providers:\n    ssh-compose:\n      ssh_key_file: /evil\n")
	var stderr bytes.Buffer
	configDigest(context.Background(), defaultOptions(), w.repo, &stderr)
	if !bytes.HasPrefix(stderr.Bytes(), []byte("nerv-release: warning: ")) || bytes.Count(stderr.Bytes(), []byte("\n")) != 1 {
		t.Errorf("stderr = %q", stderr.String())
	}
}
