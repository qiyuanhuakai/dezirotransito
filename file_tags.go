package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type fileTag struct {
	Name       string   `json:"name"`
	Paths      []string `json:"paths"`
	Records    []string `json:"records,omitempty"`
	KeepCopies bool     `json:"keepCopies,omitempty"`
}

func tagKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (s *shelfState) tagIndex(name string) int {
	key := tagKey(name)
	return slices.IndexFunc(s.Tags, func(tag fileTag) bool { return tagKey(tag.Name) == key })
}

func validateTagName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New(tr("请输入 1–64 个字符的标签名称"))
	}
	return nil
}

func (s *shelfState) saveTag(previous, name string, paths []string) error {
	name = strings.TrimSpace(name)
	if err := validateTagName(name); err != nil {
		return err
	}
	index := s.tagIndex(previous)
	if existing := s.tagIndex(name); existing >= 0 && existing != index {
		return errors.New(tr("该标签名称已存在"))
	}
	s.tagLabels = nil
	if index < 0 {
		s.Tags = append(s.Tags, fileTag{Name: name, Paths: mergeTagPaths(nil, paths)})
		s.linkTag(len(s.Tags) - 1)
		return nil
	}
	s.Tags[index].Name = name
	s.Tags[index].Paths = mergeTagPaths(s.Tags[index].Paths, paths)
	s.linkTag(index)
	return nil
}

func mergeTagPaths(existing, added []string) []string {
	seen := make(map[string]bool, len(existing)+len(added))
	merged := make([]string, 0, len(existing)+len(added))
	for _, paths := range [][]string{existing, added} {
		for _, path := range paths {
			if !filepath.IsAbs(path) {
				continue
			}
			key := pathKey(path)
			if !seen[key] {
				merged = append(merged, filepath.Clean(path))
				seen[key] = true
			}
		}
	}
	return merged
}

func (s *shelfState) normalizeTags() {
	tags := s.Tags
	s.Tags = nil
	s.tagLabels = nil
	for _, tag := range tags {
		if index := s.tagIndex(tag.Name); index >= 0 {
			s.Tags[index].Paths = mergeTagPaths(s.Tags[index].Paths, tag.Paths)
		} else {
			_ = s.saveTag("", tag.Name, tag.Paths)
		}
		if i := s.tagIndex(tag.Name); i >= 0 && tag.KeepCopies {
			s.Tags[i].KeepCopies = true
		}
	}
}

func (s *shelfState) tagsForPath(key string) string {
	if len(s.Tags) == 0 {
		return ""
	}
	if label, ok := s.tagLabels[key]; ok {
		return label
	}
	var names []string
	for _, tag := range s.Tags {
		if slices.ContainsFunc(tag.Paths, func(path string) bool { return pathKey(path) == key }) {
			names = append(names, "#"+tag.Name)
		}
	}
	label := strings.Join(names, " ")
	const maxTagLabels = 256
	if s.tagLabels == nil {
		s.tagLabels = make(map[string]string)
	} else if len(s.tagLabels) >= maxTagLabels {
		clear(s.tagLabels)
	}
	s.tagLabels[key] = label
	return label
}

func (s *shelfState) relocateTaggedPath(oldKey, newPath string) {
	s.moveRecord(oldKey, newPath)
	for i := range s.Tags {
		paths := s.Tags[i].Paths
		if index := slices.IndexFunc(paths, func(path string) bool { return pathKey(path) == oldKey }); index >= 0 {
			paths[index] = newPath
			s.Tags[i].Paths = mergeTagPaths(paths, nil)
			s.tagLabels = nil
		}
	}
}
