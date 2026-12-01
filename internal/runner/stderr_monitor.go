package runner

import (
	"bytes"
	"sync"
)

const (
	maxStderrInspectLine = 8 * 1024
	stderrOverlapBytes   = 256
)

// stderrMonitor tees writes into a RingBuffer while streaming line-by-line
// through an optional soft-deny matcher so notices evicted from the trailing
// 64KB diagnostic buffer are still detected.
type stderrMonitor struct {
	ring    *RingBuffer
	matcher func(string) bool

	mu            sync.Mutex
	partial       []byte
	softDenyCount int
}

func newStderrMonitor(ring *RingBuffer, matcher func(string) bool) *stderrMonitor {
	return &stderrMonitor{
		ring:    ring,
		matcher: matcher,
	}
}

func (m *stderrMonitor) Write(p []byte) (int, error) {
	n, err := m.ring.Write(p)
	if m.matcher == nil || len(p) == 0 {
		return n, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	data := p
	for len(data) > 0 {
		idx := bytes.IndexByte(data, '\n')
		if idx >= 0 {
			m.partial = append(m.partial, data[:idx]...)
			m.inspectLocked(m.partial)
			m.partial = m.partial[:0]
			data = data[idx+1:]
			continue
		}
		m.partial = append(m.partial, data...)
		if len(m.partial) >= maxStderrInspectLine {
			m.inspectLocked(m.partial)
			keep := stderrOverlapBytes
			if keep > len(m.partial) {
				keep = len(m.partial)
			}
			copy(m.partial[:keep], m.partial[len(m.partial)-keep:])
			m.partial = m.partial[:keep]
		}
		break
	}
	return n, err
}

func (m *stderrMonitor) Finish() {
	if m.matcher == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.partial) > 0 {
		m.inspectLocked(m.partial)
		m.partial = m.partial[:0]
	}
}

func (m *stderrMonitor) inspectLocked(line []byte) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	if m.matcher(string(trimmed)) {
		m.softDenyCount++
	}
}

func (m *stderrMonitor) SoftDenyCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.softDenyCount
}
