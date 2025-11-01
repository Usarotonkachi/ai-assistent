package context

import (
	"sync"
)

// ContextStore — простое хранилище данных между шагами агента.
// Можно использовать для сохранения промежуточной информации:
// например, найденные ссылки, текст вакансий, статусы и т.д.
type ContextStore struct {
	mu    sync.RWMutex
	store map[string]string
}

func New() *ContextStore {
	return &ContextStore{
		store: make(map[string]string),
	}
}

// Set сохраняет значение по ключу.
func (c *ContextStore) Set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = value
}

// Get возвращает значение по ключу.
func (c *ContextStore) Get(key string) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	val, ok := c.store[key]
	return val, ok
}

// Delete удаляет значение.
func (c *ContextStore) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.store, key)
}

// All возвращает копию всех данных.
func (c *ContextStore) All() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	copy := make(map[string]string)
	for k, v := range c.store {
		copy[k] = v
	}
	return copy
}
