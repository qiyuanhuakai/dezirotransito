package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MyGo beta.6 emits two literal English MessageBoxes in both CloseApp
// functions. Use NSIS LangStrings until MyGo localizes them upstream.
// Build a private copy of cmd/mygo against the exact SDK in go.mod.
// The cache, the application and other builds are left untouched.
func buildWindows(args []string) error {
	mod := exec.Command("go", "mod", "download", "-json", "github.com/egoist/mygo")
	mod.Stderr = os.Stderr
	data, err := mod.Output()
	if err != nil {
		return err
	}
	var sdk struct{ Dir, Version string }
	if err := json.Unmarshal(data, &sdk); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "deziro-installer-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err := os.CopyFS(work, os.DirFS(filepath.Join(sdk.Dir, "cmd", "mygo"))); err != nil {
		return err
	}
	// The CLI imports MyGo's internal packages.
	module := "module github.com/egoist/mygo/localinstaller\n\ngo 1.27.3\n\nrequire github.com/egoist/mygo " + sdk.Version + "\n"
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(module), 0600); err != nil {
		return err
	}
	source := filepath.Join(work, "nsis.go")
	raw, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	code := string(raw)
	for suffix, key := range map[string]string{
		" is running. Close it to continue?":          "DEZIRO_RUNNING",
		" is still running. Quit it, then try again.": "DEZIRO_STUCK",
	} {
		literal := fmt.Sprintf("nsisString(c.windowsName() + %q)", suffix)
		if strings.Count(code, literal) != 1 {
			return fmt.Errorf("MyGo installer template changed: review localization of %s", key)
		}
		code = strings.Replace(code, literal, fmt.Sprintf("%q", `"$(`+key+`)"`), 1)
	}

	if err := os.WriteFile(source, []byte(code), 0600); err != nil {
		return err
	}
	tool := filepath.Join(work, "mygo.exe")
	compile := exec.Command("go", "build", "-mod=mod", "-o", tool, ".")
	compile.Dir, compile.Stdout, compile.Stderr = work, os.Stdout, os.Stderr
	if err := compile.Run(); err != nil {
		return err
	}
	build := exec.Command(tool, append([]string{"build"}, args...)...)
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	return build.Run()
}
