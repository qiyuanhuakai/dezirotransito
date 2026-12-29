package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirotransito/internal/app"
	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
	"github.com/qiyuanhuakai/dezirotransito/locales"
	"golang.org/x/mod/semver"
)

// Query ownership rather than guessing from /etc/os-release. Machines can
// have several package managers installed at the same time.
type linuxInstallation struct{ Format, Version string }

const pkexecPath = "/usr/bin/pkexec"

func missingLinuxAuthorization() error {
	return errors.New(locales.Translate("需要 pkexec 和桌面授权服务，请检查 polkit 或从发布页下载安装包。"))
}

func managerCommand(ctx context.Context, tool string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/"+tool, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	return cmd
}

func installedLinuxPackage(ctx context.Context) (linuxInstallation, error) {
	return queryLinuxPackage(func(tool string, args ...string) string {
		out, err := managerCommand(ctx, tool, args...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	})
}

func queryLinuxPackage(query func(string, ...string) string) (linuxInstallation, error) {
	const name = linuxpkg.Name
	const exe = linuxpkg.Executable
	var pkg linuxInstallation
	owner, ownedPath, _ := strings.Cut(query("dpkg-query", "-S", exe), ": ")
	if ownedPath == exe && (owner == name || owner == name+":"+runtime.GOARCH) {
		v := query("dpkg-query", "-W", "-f=${Version}", name)
		pkg = linuxInstallation{"deb", strings.Replace(v, "~", "-", 1)}
	} else if fields := strings.Fields(query("rpm", "-qf", "--qf", "%{NAME} %{VERSION}", exe)); len(fields) == 2 && fields[0] == name {
		pkg = linuxInstallation{"rpm", strings.Replace(fields[1], "~", "-", 1)}
	} else if query("pacman", "-Qoq", exe) == name+"-bin" {
		fields := strings.Fields(query("pacman", "-Q", name+"-bin"))
		if len(fields) == 2 && fields[0] == name+"-bin" {
			if i := strings.LastIndexByte(fields[1], '-'); i > 0 {
				pkg = linuxInstallation{"arch", strings.ReplaceAll(fields[1][:i], "_", "-")}
			}
		}
	}
	if !semver.IsValid("v" + pkg.Version) {
		return linuxInstallation{}, errors.New(locales.Translate("无法确认安装包归属或版本，请通过系统包管理器更新。"))
	}
	return pkg, nil
}

func authorizeLinuxPackage(p linuxpkg.Package, f *os.File) error {
	// No shell, package path or installer arguments from the user or feed.
	// Once started, don't interrupt a package transaction on UI shutdown.
	cmd := exec.Command(pkexecPath, "--disable-internal-agent", linuxpkg.Executable, "--install-linux-update")
	return runLinuxAuthorization(cmd, p, f)
}

func runLinuxAuthorization(cmd *exec.Cmd, p linuxpkg.Package, f io.Reader) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	cmd.Stdin = io.MultiReader(bytes.NewReader(append(raw, '\n')), f)
	if _, err = cmd.Output(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 126 {
			return context.Canceled
		}
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || exit != nil && exit.ExitCode() == 127 {
			return missingLinuxAuthorization()
		}
		if exit != nil && len(exit.Stderr) != 0 {
			return errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
	}
	return err
}

func installLinuxUpdate() error {
	path, err := app.ExecutablePath()
	if err != nil || path != linuxpkg.Executable || os.Geteuid() != 0 {
		return errors.New("system package authorization required")
	}
	return installLinuxStream(os.Stdin, linuxUpdateKey())
}

// Re-check the signed descriptor and all bytes on the privileged side.
// Only the package manager sees the root-owned temporary file.
func installLinuxStream(src io.Reader, key ed25519.PublicKey) error {
	in := bufio.NewReader(src)
	header, err := in.ReadSlice('\n')
	if err != nil {
		return err
	}
	var p linuxpkg.Package
	if err = json.Unmarshal(header, &p); err != nil {
		return err
	}
	if err = p.Verify(key, p.Version, runtime.GOARCH, p.Format); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("/var/tmp", "deziro-upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, p.Filename())
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = errors.Join(p.CopyVerified(f, in), f.Close()); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	installed, err := installedLinuxPackage(ctx)
	if err != nil {
		return err
	}
	if installed.Format != p.Format || !newerLinuxVersion(p.Version, installed.Version) {
		return errors.New("package format or installed version changed")
	}
	if err = upgradeLinuxPackage(installed.Format, file); err != nil {
		return err
	}
	updated, err := installedLinuxPackage(context.Background())
	if err != nil {
		return err
	}
	if updated.Format != p.Format || updated.Version != p.Version {
		return errors.New("package upgrade could not be confirmed")
	}
	return nil
}

func upgradeLinuxPackage(format, path string) error {
	run := func(tool string, args ...string) error {
		cmd := managerCommand(context.Background(), tool, args...)
		if _, err := cmd.Output(); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && len(exit.Stderr) > 0 {
				return fmt.Errorf("%s: %s", tool, bytes.TrimSpace(exit.Stderr))
			}
			return fmt.Errorf("%s: %w", tool, err)
		}
		return nil
	}
	switch format {
	case "deb":
		if err := run("dpkg", "--no-act", "--install", path); err != nil {
			return err
		}
		return run("dpkg", "--install", path)
	case "rpm":
		return run("rpm", "-U", path)
	case "arch":
		return run("pacman", "--noconfirm", "-U", path)
	default:
		return errors.New("unknown Linux package format")
	}
}
