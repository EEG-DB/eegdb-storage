package coldstorage

import (
	"fmt"
	"strings"
)

// OpenBackend creates a cold storage backend from config fields.
func OpenBackend(provider, localDir string) (Backend, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", "local":
		if localDir == "" {
			return nil, fmt.Errorf("cold_storage.local_dir required for local provider")
		}
		return NewLocalBackend(localDir)
	default:
		return nil, fmt.Errorf("unknown cold_storage provider: %q", provider)
	}
}
