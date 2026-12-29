package config

import (
	"strings"
	"testing"
)

func TestImagesConfig(t *testing.T) {
	cfg, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := ImagesConfig{
		MaxSizeBytes: 5242880, MaxOutputSizeBytes: 5242880, MaxWidth: 4096, MaxHeight: 4096,
		MaxPixels: 16777216, JPEGQuality: 85, MaxConcurrentProcessing: 2,
	}
	if cfg.Images != want {
		t.Fatalf("defaults = %+v, want %+v", cfg.Images, want)
	}
	for _, tc := range []struct{ key, value string }{
		{"IMAGES_MAX_SIZE_BYTES", "0"},
		{"IMAGES_MAX_OUTPUT_SIZE_BYTES", "-1"},
		{"IMAGES_MAX_WIDTH", "65536"},
		{"IMAGES_MAX_HEIGHT", "0"},
		{"IMAGES_MAX_PIXELS", "0"},
		{"IMAGES_JPEG_QUALITY", "101"},
		{"IMAGES_MAX_CONCURRENT_PROCESSING", "0"},
		{"IMAGES_CLEANUP_INTERVAL", "0s"},
		{"IMAGES_PENDING_TTL", "-1h"},
		{"IMAGES_DELETED_RETENTION", "0s"},
		{"IMAGES_CLEANUP_BATCH_SIZE", "0"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			cfg, err := parseAuthTestConfig(map[string]string{tc.key: tc.value})
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected validation error for %s, got %v", tc.key, err)
			}
		})
	}
}
