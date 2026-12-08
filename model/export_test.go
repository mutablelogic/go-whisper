package model

// SetEndpoint sets where hf:// files are pulled from
func SetEndpoint(m *Manager, endpoint string) {
	m.endpoint = endpoint
}
