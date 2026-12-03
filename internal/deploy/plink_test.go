package deploy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// A real ed25519 host key and the fingerprint ssh-keygen -lf prints for it.
const (
	pinnedKey   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIL9v8yojyveFOtg1jXIBjaJOv0yBUbJQEnOF/XsGEXT/"
	pinnedFP    = "SHA256:IzWocPKuqZbM+j9+S4wztfIb7CYGs+Uqyqe23DqA9Jc"
	hashedEntry = "|1|4CGq3oafwmWFteJzuxVna92RBW4=|oyPPXrzLhJiXsU3mURClkUjygcI= " + pinnedKey
)

func knownHostsFile(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHostKeyFingerprint(t *testing.T) {
	for name, line := range map[string]string{
		"plain":  "10.2.0.126 " + pinnedKey,
		"list":   "srv01,10.2.0.126 " + pinnedKey,
		"hashed": hashedEntry,
	} {
		kh := knownHostsFile(t, "# comment", "10.9.9.9 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOther", line)
		fp, err := HostKeyFingerprint(kh, "10.2.0.126", 22)
		if err != nil || fp != pinnedFP {
			t.Errorf("%s: fingerprint %q, %v; want %s", name, fp, err, pinnedFP)
		}
	}
	kh := knownHostsFile(t, "[10.2.0.126]:2222 "+pinnedKey)
	if fp, err := HostKeyFingerprint(kh, "10.2.0.126", 2222); err != nil || fp != pinnedFP {
		t.Errorf("non-default port: %q, %v", fp, err)
	}
	if _, err := HostKeyFingerprint(kh, "10.2.0.126", 22); err == nil {
		t.Error("a key pinned for port 2222 matched port 22")
	}
	if _, err := HostKeyFingerprint(knownHostsFile(t, "10.0.0.5 "+pinnedKey), "10.2.0.126", 22); err == nil {
		t.Error("an unpinned host returned a fingerprint")
	}
}

func plinkSSH(f *fakeProc, kh string) SSH {
	return SSH{Proc: f, Auth: "password", KnownHosts: kh, Port: 22, Env: []string{"PATH=/bin"}, GOOS: "windows", Plink: `C:\PuTTY\plink.exe`}
}

func TestSSH_WindowsPasswordUsesPlink(t *testing.T) {
	kh := knownHostsFile(t, "10.0.0.1 "+pinnedKey)
	var pwfile, seen string
	f := &fakeProc{answer: func(c proc.Command) (proc.Result, error) {
		pwfile = c.Args[slices.Index(c.Args, "-pwfile")+1]
		data, _ := os.ReadFile(pwfile)
		seen = string(data)
		return proc.Result{Stdout: []byte("ok\n")}, nil
	}}
	out, err := plinkSSH(f, kh).Run(context.Background(), target("staging"), "docker ps", nil)
	if err != nil || out != "ok\n" {
		t.Fatalf("out %q, err %v", out, err)
	}
	c := f.cmds[0]
	want := []string{"-ssh", "-batch", "-no-antispoof", "-P", "22", "-l", "deploy", "-hostkey", pinnedFP, "-pwfile", pwfile, "10.0.0.1", "docker ps"}
	if c.Name != `C:\PuTTY\plink.exe` || !slices.Equal(c.Args, want) {
		t.Errorf("command %s %q\nwant %q", c.Name, c.Args, want)
	}
	if seen != "s3cr3t" {
		t.Errorf("pwfile held %q during the run", seen)
	}
	if _, err := os.Stat(pwfile); !os.IsNotExist(err) {
		t.Errorf("pwfile %s left behind (%v)", pwfile, err)
	}
	if strings.Contains(strings.Join(append(c.Args, c.Env...), " "), "s3cr3t") {
		t.Error("the password is on the command line or in the environment")
	}
}

func TestSSH_WindowsPasswordUnpinnedHostIsNotContacted(t *testing.T) {
	f := &fakeProc{}
	_, err := plinkSSH(f, knownHostsFile(t, "10.0.0.9 "+pinnedKey)).Run(context.Background(), target("staging"), "docker ps", nil)
	if err == nil || !strings.Contains(err.Error(), "known_hosts") || len(f.cmds) != 0 {
		t.Errorf("err %v, %d commands", err, len(f.cmds))
	}
}

func TestSSH_WindowsKeyAuthKeepsOpenSSH(t *testing.T) {
	f := &fakeProc{}
	s := plinkSSH(f, "/kh")
	s.Auth, s.KeyFile = "key", "/k"
	if _, err := s.Run(context.Background(), target("staging"), "docker ps", nil); err != nil {
		t.Fatal(err)
	}
	if f.cmds[0].Name != "ssh" {
		t.Errorf("ran %s, want ssh", f.cmds[0].Name)
	}
}

func TestComposeConfig_PlinkPathAndTools(t *testing.T) {
	c := map[string]string{
		"environment": "staging", "source": "env", "ssh_auth": "password", "ssh_known_hosts": "~/.ssh/known_hosts",
		"ssh_port": "22", "ssh_connect_timeout": "10s", "update_timeout": "15m", "verify_healthy": "true",
		"version_label": "l", "verify_timeout": "60s", "plink_path": `C:\PuTTY\plink.exe`,
	}
	s, err := composeConfig(c, "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.toolsOn("windows"); len(got) != 0 {
		t.Errorf("windows tools %q", got)
	}
	if got := s.toolsOn("linux"); !slices.Equal(got, []string{"sshpass"}) {
		t.Errorf("linux tools %q", got)
	}
}
