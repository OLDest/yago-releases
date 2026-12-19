package offline

import "context"

// DeletePlaylist cancels and drains that collection's active download before deleting its metadata.
// DeletePlaylist cancels or waits for the current download before removing the collection.
func (m *Manager) DeletePlaylist(ctx context.Context, id string) error {
	m.mu.Lock()
	if m.deleting == nil {
		m.deleting = map[string]bool{}
	}
	m.deleting[id] = true
	jobs := m.jobs[:0]
	for _, j := range m.jobs {
		if j.Playlist != id {
			jobs = append(jobs, j)
		}
	}
	clear(m.jobs[len(jobs):])
	m.jobs = jobs
	var done <-chan struct{}
	if m.current != nil && m.current.Playlist == id {
		if m.activeCancel != nil {
			m.activeCancel()
		}
		done = m.activeDone
	}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.deleting, id); m.mu.Unlock(); m.signal() }()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.library.DeletePlaylist(id)
}
