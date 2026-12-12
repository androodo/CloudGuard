package store

import (
	"cloudguard/internal/core"
	"context"
	"sort"
	"strings"
	"sync"
)

type Memory struct {
	mu   sync.Mutex
	rows map[string]core.Row
}

func NewMemory() *Memory { return &Memory{rows: make(map[string]core.Row)} }
func (m *Memory) Get(_ context.Context, a, k string) (core.Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[a+"|"+k]
	if !ok {
		return r, core.ErrMissing
	}
	return r, nil
}
func (m *Memory) List(_ context.Context, a, prefix string) ([]core.Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core.Row
	for k, v := range m.rows {
		if strings.HasPrefix(k, a+"|"+prefix) {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
func (m *Memory) Commit(_ context.Context, a string, w []core.Write) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range w {
		if m.rows[a+"|"+x.Key].Version != x.Expected {
			return core.ErrConflict
		}
	}
	for _, x := range w {
		if !x.Check {
			m.rows[a+"|"+x.Key] = core.Row{Key: x.Key, Version: x.Expected + 1, Data: x.Data}
		}
	}
	return nil
}
