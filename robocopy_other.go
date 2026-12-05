//go:build !windows

package main

import (
	"context"
	"os"
)

type roboScheduler struct {
	processes int
	storage   func() seekProfile
}

func newRoboScheduler(int) *roboScheduler { return &roboScheduler{processes: 1} }
func (*roboScheduler) plan(_ context.Context, _ []transferItem, groups [][]int, _, _ string) [][]int {
	return groups
}
func (*roboScheduler) stageItem(context.Context, *transferBatch, string, string, os.FileInfo, map[string]fileIdentity) (string, error) {
	return "", errWindowsCopy
}
