package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// symlinkRefusal builds a clear refusal message naming path.
func symlinkRefusal(path, reason string) error {
	return fmt.Errorf("refusing %s: %s", path, reason)
}

// CheckDirNotSymlinkEscape Lstat's dir; refuses when it is itself a
// symlink. When it exists as a real directory, it must resolve
// (filepath.EvalSymlinks) to somewhere under repoRoot's own resolved
// path, and never to the global configuration directory: a cloned
// repository must never be able to redirect its own .ai-workflow
// directory into the user's global configuration (or anywhere else)
// through a symlink, which would otherwise let repository-derived,
// untrusted content bypass the personal-key protection entirely. A
// missing dir is not an error (a fresh init creates it).
func CheckDirNotSymlinkEscape(dir, repoRoot, globalConfigDir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return symlinkRefusal(dir, "a cloned repository must not redirect its .ai-workflow directory through a symlink")
	}
	if !info.IsDir() {
		return symlinkRefusal(dir, "expected a directory")
	}

	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	resolvedRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return symlinkRefusal(dir, fmt.Sprintf("it resolves outside the repository (%s)", resolvedDir))
	}
	if globalConfigDir != "" {
		if resolvedGlobal, err := filepath.EvalSymlinks(globalConfigDir); err == nil && resolvedDir == resolvedGlobal {
			return symlinkRefusal(dir, "it resolves to the global configuration directory")
		}
	}
	return nil
}

// CheckFileNotSymlink Lstat's path; refuses when it already exists as
// a symlink. A cloned repository must never be able to redirect a
// config file a command is about to read from or write to -- release.yaml
// (the write target) or, with --import, nerv's own config.yaml (the
// read source) -- to a file outside the repository. A missing file is
// not an error.
func CheckFileNotSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return symlinkRefusal(path, "a cloned repository must not redirect this file through a symlink")
	}
	return nil
}

// CheckRepoWrite refuses a write under the repository at root that a
// cloned repository could redirect: its .ai-workflow directory must be a
// real directory inside root (and not the global configuration directory
// holding globalPath), and neither files nor root's .gitignore may be a
// symlink.
func CheckRepoWrite(root, globalPath string, files ...string) error {
	globalDir := ""
	if globalPath != "" {
		globalDir = filepath.Dir(globalPath)
	}
	if err := CheckDirNotSymlinkEscape(filepath.Join(root, ".ai-workflow"), root, globalDir); err != nil {
		return err
	}
	for _, f := range append(files, filepath.Join(root, ".gitignore")) {
		if err := CheckFileNotSymlink(f); err != nil {
			return err
		}
	}
	return nil
}
