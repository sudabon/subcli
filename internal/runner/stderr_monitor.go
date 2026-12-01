package runner

import (
	"bytes"
	"strings"
	"sync"
)

const (
	maxStderrInspectLine = 8 * 1024
	stderrOverlapBytes   = 256
	maxSoftDenyActions   = 8
)

// stderrMonitor tees writes into a RingBuffer while streaming line-by-line
// through an optional soft-deny matcher so notices evicted from the trailing
// diagnostic buffer are still detected.
type stderrMonitor struct {
	ring            *RingBuffer
	matcher         func(string) bool
	actionExtractor func(string) string

	mu              sync.Mutex
	partial         []byte
	lineMatched     bool
	softDenyCount   int
	softDenyActions []string
	seenActions     map[string]struct{}
}

func newStderrMonitor(ring *RingBuffer, matcher func(string) bool, actionExtractor func(string) string) *stderrMonitor {
	return &stderrMonitor{
		ring:            ring,
		matcher:         matcher,
		actionExtractor: actionExtractor,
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
			m.lineMatched = false
			data = data[idx+1:]
			continue
		}
		m.partial = append(m.partial, data...)
		if len(m.partial) >= maxStderrInspectLine {
			m.inspectLocked(m.partial)
			if m.lineMatched {
				m.partial = m.partial[:0]
			} else {
				keep := stderrOverlapBytes
				if keep > len(m.partial) {
					keep = len(m.partial)
				}
				copy(m.partial[:keep], m.partial[len(m.partial)-keep:])
				m.partial = m.partial[:keep]
			}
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
	m.lineMatched = false
}

func (m *stderrMonitor) inspectLocked(line []byte) {
	if m.lineMatched {
		return
	}
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	text := string(trimmed)
	if m.matcher(text) {
		m.softDenyCount++
		m.lineMatched = true
		if m.actionExtractor != nil && len(m.softDenyActions) < maxSoftDenyActions {
			if action := strings.TrimSpace(m.actionExtractor(text)); action != "" {
				if m.seenActions == nil {
					m.seenActions = make(map[string]struct{})
				}
				if _, exists := m.seenActions[action]; !exists {
					m.seenActions[action] = struct{}{}
					m.softDenyActions = append(m.softDenyActions, action)
				}
			}
		}
	}
}

func (m *stderrMonitor) SoftDenyCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.softDenyCount
}

func (m *stderrMonitor) SoftDenyActions() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.softDenyActions) == 0 {
		return nil
	}
	out := make([]string, len(m.softDenyActions))
	copy(out, m.softDenyActions)
	return out
}
