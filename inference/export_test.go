package inference

import "time"

// UnloadExpired unloads the models whose keep-alive passed before now, and
// which no task is using, and returns their engines and ids
func UnloadExpired(m *Manager, now time.Time) ([]string, error) {
	return m.unloadExpired(now)
}
