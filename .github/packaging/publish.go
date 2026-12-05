package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// GitHub Releases consumes only the packages that passed verification.
func (c config) publish() error {
	tag := os.Getenv("GITHUB_REF_NAME")
	if tag != "v"+c.Version || os.Getenv("GITHUB_REF_TYPE") != "tag" {
		return fmt.Errorf("release tag %q does not match configured version %q", tag, c.Version)
	}
	if err := c.verify(); err != nil {
		return err
	}

	log, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return err
	}
	var notes strings.Builder
	selected := false
	for _, line := range strings.Split(strings.ReplaceAll(string(log), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "## ") {
			if selected {
				break
			}
			selected = line == "## "+c.Version
		}
		if selected {
			notes.WriteString(line + "\n")
		}
	}
	if !selected {
		return fmt.Errorf("no release notes for %s", tag)
	}
	note, err := os.CreateTemp("", "release-notes-*.md")
	if err != nil {
		return err
	}
	defer os.Remove(note.Name())
	if _, err := note.WriteString(notes.String()); err != nil {
		note.Close()
		return err
	}
	if err := note.Close(); err != nil {
		return err
	}

	files, err := filepath.Glob("packages/*")
	if err != nil {
		return err
	}
	var sums bytes.Buffer
	for _, path := range files {
		sum, err := digest(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sum, filepath.Base(path))
	}
	checks := filepath.Join("packages", "SHA256SUMS.txt")
	if err := os.WriteFile(checks, sums.Bytes(), 0644); err != nil {
		return err
	}
	flag := "--latest"
	core, _, _ := strings.Cut(c.Version, "+")
	if strings.Contains(core, "-") {
		flag = "--prerelease"
	}
	args := []string{"release", "create", tag, "--verify-tag", flag, "--notes-file", note.Name(), "--title", c.Name + " " + tag}
	cmd := exec.Command("gh", append(append(args, files...), checks)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
