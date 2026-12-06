package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/egoist/mygo/transfer"
)

const nautilusAction = "Send to dezirotransito"

func desktopLaunchArgs(args []string) []string {
	if filepath.Base(args[0]) != nautilusAction {
		return args
	}
	selection := os.Getenv("NAUTILUS_SCRIPT_SELECTED_URIS")
	if selection == "" {
		return append([]string{args[0], "--collect"}, args[1:]...)
	}
	data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.URIList, []byte(selection))))
	paths, _ := data.Files()
	return append([]string{args[0], "--collect"}, paths...)
}

func (a *application) registerDesktopActions() error {
	// Packaged builds install this command. Skip temporary development executables.
	command, err := exec.LookPath(appName)
	if err != nil {
		return nil
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return installLinuxDesktopActions(data, command)
}

func installLinuxDesktopActions(data, command string) error {
	const name = "io.github.qiyuanhuakai.dezirotransito.desktop"
	const thunar = `[Desktop Entry]
Type=Application
Name=dezirotransito
Icon=dezirotransito
TryExec=dezirotransito
Exec=dezirotransito --collect %F
`
	const dolphin = `[Desktop Entry]
Type=Service
MimeType=application/octet-stream;inode/directory;
Actions=collect;

[Desktop Action collect]
Name=Send to dezirotransito
Name[zh_CN]=发送到 dezirotransito
Name[eo]=Sendi al dezirotransito
Icon=dezirotransito
Exec=dezirotransito --collect %F
`
	return errors.Join(
		writeDesktopEntry(filepath.Join(data, "Thunar", "sendto", name), thunar, 0o644),
		writeDesktopEntry(filepath.Join(data, "kio", "servicemenus", name), dolphin, 0o755),
		linkNautilusAction(filepath.Join(data, "nautilus", "scripts", nautilusAction), command),
	)
}

func writeDesktopEntry(path, entry string, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == entry {
		return os.Chmod(path, mode)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dezirotransito-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(entry)
	if err := errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func linkNautilusAction(path, command string) error {
	if existing, err := os.Readlink(path); err == nil && existing == command {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	err := os.Symlink(command, path)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("Nautilus action already exists: %s", path)
	}
	return err
}
