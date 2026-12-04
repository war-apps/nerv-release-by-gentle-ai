package deploy

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/proc"
)

// HostKeyFingerprint returns the SHA256 fingerprint (as ssh-keygen -l
// prints it, SHA256:<base64>) of the key pinned for host on port in the
// OpenSSH known_hosts file at path: a plain, listed or hashed (|1|) entry.
// A host with no pinned key is an error.
func HostKeyFingerprint(path, host string, port int) (string, error) {
	pattern := host
	if port != 22 {
		pattern = "[" + host + "]:" + strconv.Itoa(port)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("reading the known_hosts file %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 || strings.HasPrefix(fields[0], "#") || strings.HasPrefix(fields[0], "@") {
			continue
		}
		if !hostsMatch(fields[0], pattern) {
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil {
			continue
		}
		sum := sha256.Sum256(blob)
		return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("reading the known_hosts file %s: %w", path, err)
	}
	return "", fmt.Errorf("the host key of %s is not pinned in the known_hosts file %s: pin it after checking its fingerprint (ssh-keyscan -t ed25519 %s)", pattern, path, host)
}

// hostsMatch reports whether a known_hosts host field names pattern: a
// comma-separated list of names, or a hashed |1|<salt>|<hash> entry.
func hostsMatch(field, pattern string) bool {
	if rest, ok := strings.CutPrefix(field, "|1|"); ok {
		saltB64, hashB64, ok := strings.Cut(rest, "|")
		if !ok {
			return false
		}
		salt, err1 := base64.StdEncoding.DecodeString(saltB64)
		want, err2 := base64.StdEncoding.DecodeString(hashB64)
		if err1 != nil || err2 != nil {
			return false
		}
		m := hmac.New(sha1.New, salt)
		m.Write([]byte(pattern))
		return hmac.Equal(m.Sum(nil), want)
	}
	for _, name := range strings.Split(field, ",") {
		if strings.EqualFold(name, pattern) {
			return true
		}
	}
	return false
}

// runPlink runs the remote command with PuTTY's plink (Windows, auth
// password): the host key is the fingerprint pinned in KnownHosts
// (-hostkey; an unpinned host is never contacted) and the password goes
// through a temporary -pwfile, removed afterwards, never on a command line.
func (s SSH) runPlink(ctx context.Context, t Target, remote string, stream io.Writer) (string, error) {
	fp, err := HostKeyFingerprint(s.KnownHosts, t.Host, s.Port)
	if err != nil {
		return "", fmt.Errorf("%s: %v", t.Where(), err)
	}
	pw, err := os.CreateTemp("", "nerv-plink-*")
	if err != nil {
		return "", fmt.Errorf("%s: creating the plink password file: %w", t.Where(), err)
	}
	defer os.Remove(pw.Name())
	_, werr := pw.WriteString(t.Password)
	if cerr := pw.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return "", fmt.Errorf("%s: writing the plink password file: %w", t.Where(), werr)
	}
	c := proc.Command{Name: s.Plink, Env: append([]string(nil), s.Env...), Args: []string{
		"-ssh", "-batch", "-no-antispoof", "-P", strconv.Itoa(s.Port), "-l", t.User,
		"-hostkey", fp, "-pwfile", pw.Name(), t.Host, remote,
	}}
	if stream != nil {
		c.Stdout, c.Stderr = stream, stream
	}
	res, err := s.Proc.Run(ctx, c)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return string(res.Stdout), fmt.Errorf("%s: plink is not installed at %s (set ssh-compose.plink_path): %w", t.Where(), s.Plink, err)
		}
		if detail := tail(res); detail != "" {
			return string(res.Stdout), fmt.Errorf("%s: plink: %v: %s", t.Where(), err, detail)
		}
		return string(res.Stdout), fmt.Errorf("%s: plink: %w", t.Where(), err)
	}
	return string(res.Stdout), nil
}

// usesPlink reports whether this SSH runs through plink: Windows with auth
// password (sshpass does not exist there).
func (s SSH) usesPlink() bool {
	return s.GOOS == "windows" && s.Auth == "password"
}
