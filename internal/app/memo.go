package app

import "sync"

// memo keeps up to size answers in memory. When full it starts again.
type memo[V any] struct {
	size int

	mu   sync.Mutex
	kept map[string]V
}

// get returns the kept answer of key, or loads and keeps it. Errors are not kept.
func (m *memo[V]) get(key string, load func() (V, error)) (V, error) {
	m.mu.Lock()
	value, ok := m.kept[key]
	m.mu.Unlock()
	if ok {
		return value, nil
	}
	value, err := load()
	if err != nil {
		return value, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept == nil || len(m.kept) >= m.size {
		m.kept = map[string]V{}
	}
	m.kept[key] = value
	return value, nil
}

// forget drops the kept answer of key.
func (m *memo[V]) forget(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.kept, key)
}
