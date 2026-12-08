package inference

import "time"

// UnloadExpired unloads the models whose keep-alive passed before now, and
// which no task is using, and returns their engines and ids
func UnloadExpired(m *Manager, now time.Time) ([]string, error) {
	return m.unloadExpired(now)
}

// Unload unloads a model to delete it, and returns the function to call once
// it's deleted
func Unload(m *Manager, key string) (func(), error) {
	return m.unload(key)
}
