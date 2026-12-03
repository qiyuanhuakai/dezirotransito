package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type transferJob struct {
	BytesTotal  int64          `json:"bytesTotal,omitempty"`
	BytesDone   int64          `json:"bytesDone,omitempty"`
	Measured    bool           `json:"measured,omitempty"`
	Destination string         `json:"destination"`
	Engine      string         `json:"engine"`
	Conflict    string         `json:"conflict"`
	Items       []transferItem `json:"items"`
}

type transferItem struct {
	Source      string `json:"source"`
	Destination string `json:"destination,omitempty"`
	Status      string `json:"status,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

func newTransferJob(paths []string, destination, engine, conflict string) transferJob {
	job := transferJob{Destination: destination, Engine: engine, Conflict: conflict}
	for _, path := range paths {
		job.Items = append(job.Items, transferItem{Source: path})
	}
	return job
}

func (j transferJob) snapshot() *transferJob {
	j.Items = slices.Clone(j.Items)
	return &j
}

func (j transferJob) counts() (completed, skipped, attention int) {
	for _, item := range j.Items {
		switch item.Status {
		case "copied":
			completed++
		case "skipped":
			skipped++
		default:
			attention++
		}
	}
	return
}

func (j transferJob) run(ctx context.Context, update func(*transferJob)) {
	var lastUpdate time.Time
	report := func() {
		if time.Since(lastUpdate) >= 150*time.Millisecond {
			update(j.snapshot())
			lastUpdate = time.Now()
		}
	}
	meter := meterFrom(ctx)
	var sizes []int64
	if meter != nil {
		sizes = meter.prepare(ctx, j.Items)
	}
	for index := range j.Items {
		item := &j.Items[index]
		if item.Status == "copied" || item.Status == "skipped" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		item.Status, item.Detail = "copying", ""
		report()
		if meter != nil {
			meter.begin(sizes[index])
		}
		dest, skipped, err := copyEntry(ctx, item.Source, j.Destination, j.Engine, j.Conflict)
		item.Destination = dest
		switch {
		case errors.Is(err, context.Canceled):
			item.Status, item.Detail = "canceled", "复制已取消"
		case err != nil:
			item.Status, item.Detail = "failed", err.Error()
		case skipped:
			item.Status, item.Detail = "skipped", "目标已有同名项目"
		default:
			item.Status = "copied"
		}
		if meter != nil {
			meter.finish(item.Status)
			p := meter.sample(time.Now())
			j.BytesTotal, j.BytesDone, j.Measured = p.Total, p.Done, true
		}
		report()
	}
	update(j.snapshot())
}

func canonicalDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("请选择实际的文件系统目录")
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("目标需要是目录")
	}
	return canonical, nil
}

func copyEntry(ctx context.Context, source, directory, engine, conflict string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	parent, err := canonicalDirectory(directory)
	if err != nil {
		return "", false, err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", false, err
	}
	if !copyable(info, source) {
		return "", false, fmt.Errorf("不支持复制此链接或特殊文件：%s", source)
	}
	if info.IsDir() {
		realSource, err := filepath.EvalSymlinks(source)
		if err != nil {
			return "", false, err
		}
		rel, err := filepath.Rel(pathKey(realSource), pathKey(parent))
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false, fmt.Errorf("目标位于源目录内")
		}
	}
	name := filepath.Base(source)
	dest, skipped, err := collisionPath(parent, name, info.IsDir(), conflict)
	if err != nil || skipped {
		return dest, skipped, err
	}
	stage, err := os.MkdirTemp(parent, ".dezirotransito-*")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(stage)
	temp := filepath.Join(stage, name)
	if err := copyToStage(ctx, source, temp, info.IsDir(), engine); err != nil {
		return "", false, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		err := publishCopy(temp, dest)
		if err == nil {
			return dest, false, nil
		}
		if _, existsErr := os.Lstat(dest); existsErr != nil {
			return "", false, err
		}
		dest, skipped, err = collisionPath(parent, name, info.IsDir(), conflict)
		if err != nil || skipped {
			return dest, skipped, err
		}
	}
}

func collisionPath(parent, name string, directory bool, conflict string) (string, bool, error) {
	dest := filepath.Join(parent, name)
	extension := filepath.Ext(name)
	if directory || extension == name {
		extension = ""
	}
	base := strings.TrimSuffix(name, extension)
	for number := 2; ; number++ {
		_, err := os.Lstat(dest)
		if errors.Is(err, fs.ErrNotExist) {
			return dest, false, nil
		}
		if err != nil {
			return "", false, err
		}
		if conflict == "skip" {
			return dest, true, nil
		}
		dest = filepath.Join(parent, fmt.Sprintf("%s (%d)%s", base, number, extension))
	}
}
