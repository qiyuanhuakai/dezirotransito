package main

import (
	"context"
	"net/http"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/qiyuanhuakai/dezirotransito/internal/app"
)

const (
	updateStable  = app.UpdateStable
	updatePreview = app.UpdatePreview
)

type packageInstallFunc = app.PackageInstallFunc

// Keep the system proxy and MyGo's redirect and signature checks, but don't
// leave the updater's connection pool running between checks twelve hours apart.
func updateClient() *http.Client {
	client := &http.Client{Transport: releaseTransport{netproxy.Transport().Clone()}}
	updater.SetHTTPClient(client)
	return client
}

func discoverUpdate(ctx context.Context, channel string) (*mygo.Update, packageInstallFunc, error) {
	client := updateClient()
	defer client.CloseIdleConnections()
	return checkAppUpdate(ctx, client, channel)
}
