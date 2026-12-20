package main

import (
	"bytes"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

//go:embed PKGBUILD.in
var archRecipe string

func archTool(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %v: %w", name, args, err)
	}
	return string(out), nil
}
func (c config) buildArch() error {
	work, err := os.MkdirTemp("", "deziro-arch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	out, err := filepath.Abs("dist/arch")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	archV := strings.ReplaceAll(c.Version, "-", "_")
	type deb struct{ Arch, File, URL, Hash string }
	var debs []deb
	for _, a := range []struct{ goarch, arch string }{{"amd64", "x86_64"}, {"arm64", "aarch64"}} {
		files, err := filepath.Glob(filepath.Join("dist", "linux-"+a.goarch, "*.deb"))
		if err != nil {
			return err
		}
		if len(files) != 1 {
			return fmt.Errorf("expected one %s deb, found %v", a.goarch, files)
		}
		local := c.Name + "_" + archV + "_" + a.goarch + ".deb"
		if err := copyFile(files[0], filepath.Join(work, local)); err != nil {
			return err
		}
		sha, err := digest(files[0])
		if err != nil {
			return err
		}
		remote := strings.ReplaceAll(filepath.Base(files[0]), "~", ".")
		debs = append(debs, deb{a.arch, local, c.releaseURL(remote), hex.EncodeToString(sha)})
	}
	tmpl, err := template.New("PKGBUILD").Parse(archRecipe)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, struct {
		Name, ArchVersion, Repo, License string
		Debs                             []deb
	}{c.Name, archV, c.Updates.GitHub, c.License, debs}); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "PKGBUILD"), buf.Bytes(), 0644); err != nil {
		return err
	}
	info, err := archTool(work, "makepkg", "--printsrcinfo")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, ".SRCINFO"), []byte(info), 0644); err != nil {
		return err
	}
	if _, err := archTool(work, "tar", "-czf", filepath.Join(out, c.Name+"-"+c.Version+"-aur.src.tar.gz"), "--transform", "s|^|"+c.Name+"-bin/|", "PKGBUILD", ".SRCINFO"); err != nil {
		return err
	}
	base, err := os.ReadFile("/etc/makepkg.conf")
	if err != nil {
		return err
	}
	for _, d := range debs {
		conf := filepath.Join(work, "makepkg.conf")
		if err := os.WriteFile(conf, []byte(string(base)+fmt.Sprintf("\nCARCH=%q\nPKGEXT=\".pkg.tar.zst\"\n", d.Arch)), 0644); err != nil {
			return err
		}
		if _, err := archTool(work, "makepkg", "--config", conf, "--cleanbuild", "--nodeps", "--noconfirm"); err != nil {
			return err
		}
		pkg := c.Name + "-bin-" + archV + "-1-" + d.Arch + ".pkg.tar.zst"
		meta, err := archTool(work, "bsdtar", "-xOf", pkg, ".PKGINFO")
		if err != nil {
			return err
		}
		list, err := archTool(work, "bsdtar", "-tf", pkg)
		if err != nil {
			return err
		}
		if !slices.Contains(strings.Split(meta, "\n"), "arch = "+d.Arch) || !slices.Contains(strings.Split(list, "\n"), "opt/"+c.Name+"/"+c.Name) {
			return fmt.Errorf("incorrect package contents: %s", pkg)
		}
		if err := copyFile(filepath.Join(work, pkg), filepath.Join(out, pkg)); err != nil {
			return err
		}
	}
	return nil
}
