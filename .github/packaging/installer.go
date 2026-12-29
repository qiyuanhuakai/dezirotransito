package main

import (
	"os"
	"os/exec"
	"strings"
)

// Keep the CLI and SDK in sync. MyGo now supplies localized NSIS strings,
// so the installer include can provide Chinese without patching the CLI.
func buildWindows(args []string) error {
	version := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo")
	version.Stderr = os.Stderr
	output, err := version.Output()
	if err != nil {
		return err
	}
	cli := "github.com/egoist/mygo/cmd/mygo@" + strings.TrimSpace(string(output))
	build := exec.Command("go", append([]string{"run", cli, "build"}, args...)...)
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	return build.Run()
}
