//go:build !linux

package main

import (
	"context"
	"net/http"

	"github.com/egoist/mygo"
)

func installLinuxUpdate() error { return mygo.ErrUpdatesDisabled }

func checkAppUpdate(ctx context.Context, _ *http.Client, _ string) (*mygo.Update, packageInstallFunc, error) {
	next, err := mygo.Updater.Check(ctx)
	return next, nil, err
}
