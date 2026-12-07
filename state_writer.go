package main

import "slices"

// One writer owns the state file. A pending snapshot can be superseded while
// the previous one is being flushed. Closing drains the latest edit.
type stateWriter struct {
	pending chan shelfState
	done    chan struct{}
}

func newStateWriter(path string, notify func(error)) *stateWriter {
	w := &stateWriter{make(chan shelfState, 1), make(chan struct{})}
	go func() {
		defer close(w.done)
		failed := false
		for state := range w.pending {
			if path == "" {
				continue
			}
			err := saveShelf(path, state)
			if err != nil || failed {
				if notify != nil {
					go notify(err)
				}
				failed = err != nil
			}
		}
	}()
	return w
}
func (w *stateWriter) save(state shelfState) {
	state.tagLabels = nil
	state.Entries = slices.Clone(state.Entries)
	state.RecentTargets = slices.Clone(state.RecentTargets)
	state.PinnedTargets = slices.Clone(state.PinnedTargets)
	// Record contents are immutable after publication.
	state.History = slices.Clone(state.History)
	state.Tags = slices.Clone(state.Tags)
	for i := range state.Tags {
		state.Tags[i].Paths = slices.Clone(state.Tags[i].Paths)
	}
	state.Preferences.ShakeAllow = slices.Clone(state.Preferences.ShakeAllow)
	state.Preferences.ShakeBlock = slices.Clone(state.Preferences.ShakeBlock)
	// Published transfer snapshots are immutable.
	select {
	case <-w.pending:
	default:
	}
	w.pending <- state
}
func (w *stateWriter) close() { close(w.pending); <-w.done }
