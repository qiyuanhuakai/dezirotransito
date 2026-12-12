package main

import (
	"maps"
	"slices"
)

// One writer owns the state file. A pending snapshot can be superseded while
// the previous one is being flushed. Closing drains the latest edit.
type stateWriter struct {
	pending chan stateWrite
	done    chan struct{}
}

type stateWrite struct {
	state shelfState
	ack   chan error
}

func newStateWriter(path string, notify func(error)) *stateWriter {
	w := &stateWriter{make(chan stateWrite, 1), make(chan struct{})}
	go func() {
		defer close(w.done)
		failed := false
		for request := range w.pending {
			var err error
			if path != "" {
				err = saveShelf(path, request.state)
			}
			if request.ack != nil {
				request.ack <- err
			}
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
	state.byPath = nil
	state.Records = maps.Clone(state.Records)
	state.tagLabels = nil
	state.Entries = slices.Clone(state.Entries)
	state.RecentTargets = slices.Clone(state.RecentTargets)
	state.PinnedTargets = slices.Clone(state.PinnedTargets)
	// Record contents are immutable after publication.
	state.History = slices.Clone(state.History)
	state.Tags = slices.Clone(state.Tags)
	for i := range state.Tags {
		state.Tags[i].Paths = slices.Clone(state.Tags[i].Paths)
		state.Tags[i].Records = slices.Clone(state.Tags[i].Records)
	}
	state.Preferences.ShakeAllow = slices.Clone(state.Preferences.ShakeAllow)
	state.Preferences.ShakeBlock = slices.Clone(state.Preferences.ShakeBlock)
	// Published transfer snapshots are immutable.
	select {
	case <-w.pending:
	default:
	}
	w.pending <- stateWrite{state: state}
}

// The UI is the sole producer and waits for this write before retiring
// a previous version. No concurrent edit can supersede the acknowledgement.
func (w *stateWriter) commit(state shelfState) error {
	ack := make(chan error)
	w.pending <- stateWrite{state: state, ack: ack}
	return <-ack
}
func (w *stateWriter) close() { close(w.pending); <-w.done }
