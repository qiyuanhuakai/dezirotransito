package main

import (
	"path/filepath"
	"slices"
	"strings"
)

const (
	recentLimit  = 5
	pinLimit     = 4
	historyLimit = 10
	recordLimit  = 64
	recordBytes  = 16 << 10
)

type transferRecord struct {
	StartedAt   int64          `json:"startedAt,omitempty"`
	Move        bool           `json:"move,omitempty"`
	Destination string         `json:"destination"`
	Done        int            `json:"done"`
	Skipped     int            `json:"skipped,omitempty"`
	Failed      int            `json:"failed,omitempty"`
	Review      int            `json:"review,omitempty"`
	Pending     int            `json:"pending,omitempty"`
	Items       []transferItem `json:"items,omitempty"`
}

func (r transferRecord) total() int {
	return r.Done + r.Skipped + r.Failed + r.Review + r.Pending
}

func (r transferRecord) failures() []string {
	var paths []string
	for _, item := range r.Items {
		if item.Status == "failed" {
			paths = append(paths, item.Source)
		}
	}
	return paths
}

func targetIndex(paths []string, path string) int {
	key := pathKey(path)
	return slices.IndexFunc(paths, func(p string) bool { return pathKey(p) == key })
}

func cleanTargets(paths []string, limit int) []string {
	var result []string
	for _, p := range paths {
		if filepath.IsAbs(p) && targetIndex(result, p) < 0 {
			result = append(result, filepath.Clean(p))
			if len(result) == limit {
				break
			}
		}
	}
	return result
}

func (s *shelfState) rememberTarget(path string) {
	s.RecentTargets = cleanTargets(append([]string{path}, s.RecentTargets...), recentLimit)
}

func (s *shelfState) toggleTarget(path string) bool {
	if i := targetIndex(s.PinnedTargets, path); i >= 0 {
		s.PinnedTargets = slices.Delete(s.PinnedTargets, i, i+1)
	} else {
		if len(s.PinnedTargets) >= pinLimit || !filepath.IsAbs(path) {
			return false
		}
		s.PinnedTargets = append(s.PinnedTargets, filepath.Clean(path))
	}
	return true
}

func recordPriority(status string) int {
	switch status {
	case "failed":
		return 0
	case "retained", "interrupted":
		return 1
	case "skipped":
		return 3
	case "copied", "moved":
		return 4
	default:
		return 2
	}
}

// Count every selected root, but store whole paths only. Never turn a truncated
// path into a clipboard entry or a shell action.
func summarizeTransfer(j *transferJob) transferRecord {
	r := transferRecord{StartedAt: j.StartedAt, Move: j.Move, Destination: j.Destination}
	counts := [5]int{}
	for _, item := range j.Items {
		counts[recordPriority(item.Status)]++
	}
	r.Failed, r.Review, r.Pending, r.Skipped, r.Done = counts[0], counts[1], counts[2], counts[3], counts[4]
	left := recordBytes
	for priority, count := range counts {
		if count == 0 {
			continue
		}
		for _, item := range j.Items {
			if len(r.Items) == recordLimit || left == 0 {
				return r
			}
			if recordPriority(item.Status) != priority {
				continue
			}
			if len(item.Source) > left {
				continue
			}
			left -= len(item.Source)
			if len(item.Destination) > left {
				item.Destination = ""
			}
			left -= len(item.Destination)
			if len(item.Detail) > min(left, 512) {
				item.Detail = ""
			}
			left -= len(item.Detail)
			r.Items = append(r.Items, item)
		}
	}
	return r
}

func (s *shelfState) recordTransfer(j *transferJob) {
	if len(j.Items) == 0 || !filepath.IsAbs(j.Destination) {
		return
	}
	// A retry updates the same batch, including its previously finished roots.
	if len(s.History) > 0 && s.History[0].StartedAt == j.StartedAt {
		s.History = s.History[1:]
	}
	s.History = append([]transferRecord{summarizeTransfer(j)}, s.History[:min(len(s.History), historyLimit-1)]...)
}

func (s *shelfState) normalizeTransfers() {
	s.PinnedTargets = cleanTargets(s.PinnedTargets, pinLimit)
	s.RecentTargets = cleanTargets(s.RecentTargets, recentLimit)
	var history []transferRecord
	for _, r := range s.History {
		if !filepath.IsAbs(r.Destination) || strings.ContainsRune(r.Destination, 0) {
			continue
		}
		left := recordBytes
		n := 0
		for _, it := range r.Items {
			left -= len(it.Source) + len(it.Destination) + len(it.Detail)
			if left < 0 || n == recordLimit {
				break
			}
			n++
		}
		r.Items = slices.Clone(r.Items[:n])
		history = append(history, r)
		if len(history) == historyLimit {
			break
		}
	}
	s.History = history
	if j := s.Transfer; j != nil {
		if len(s.RecentTargets) == 0 {
			s.rememberTarget(j.Destination)
		}
		s.recordTransfer(j)
	}
}
