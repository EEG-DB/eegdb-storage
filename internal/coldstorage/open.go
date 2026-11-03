package coldstorage

import (
	"context"
	"fmt"
	"strings"
)

// OpenBackend creates a cold storage backend from config fields.
func OpenBackend(ctx context.Context, provider, localDir string, s3cfg S3Config) (Backend, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", "local":
		if localDir == "" {
			return nil, fmt.Errorf("cold_storage.local_dir required for local provider")
		}
		return NewLocalBackend(localDir)
	case "s3":
		return NewS3Backend(ctx, s3cfg)
	default:
		return nil, fmt.Errorf("unknown cold_storage provider: %q", provider)
	}
}
