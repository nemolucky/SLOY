package config

import (
	"fmt"
	"math"
	"time"
)

type ImagesConfig struct {
	MaxSizeBytes            int64 `env:"IMAGES_MAX_SIZE_BYTES" envDefault:"5242880"`
	MaxOutputSizeBytes      int64 `env:"IMAGES_MAX_OUTPUT_SIZE_BYTES" envDefault:"5242880"`
	MaxWidth                int   `env:"IMAGES_MAX_WIDTH" envDefault:"4096"`
	MaxHeight               int   `env:"IMAGES_MAX_HEIGHT" envDefault:"4096"`
	MaxPixels               int64 `env:"IMAGES_MAX_PIXELS" envDefault:"16777216"`
	JPEGQuality             int   `env:"IMAGES_JPEG_QUALITY" envDefault:"85"`
	MaxConcurrentProcessing int   `env:"IMAGES_MAX_CONCURRENT_PROCESSING" envDefault:"2"`
}

func (c ImagesConfig) Validate() error {
	switch {
	case c.MaxSizeBytes <= 0 || c.MaxSizeBytes >= math.MaxInt:
		return fmt.Errorf("IMAGES_MAX_SIZE_BYTES must be between 1 and %d", math.MaxInt-1)
	case c.MaxOutputSizeBytes <= 0 || c.MaxOutputSizeBytes >= math.MaxInt:
		return fmt.Errorf("IMAGES_MAX_OUTPUT_SIZE_BYTES must be between 1 and %d", math.MaxInt-1)
	case c.MaxWidth <= 0 || c.MaxWidth > 65535:
		return fmt.Errorf("IMAGES_MAX_WIDTH must be between 1 and 65535")
	case c.MaxHeight <= 0 || c.MaxHeight > 65535:
		return fmt.Errorf("IMAGES_MAX_HEIGHT must be between 1 and 65535")
	case c.MaxPixels <= 0 || c.MaxPixels > math.MaxInt/8:
		return fmt.Errorf("IMAGES_MAX_PIXELS must be between 1 and %d", math.MaxInt/8)
	case c.JPEGQuality < 1 || c.JPEGQuality > 100:
		return fmt.Errorf("IMAGES_JPEG_QUALITY must be between 1 and 100")
	case c.MaxConcurrentProcessing <= 0:
		return fmt.Errorf("IMAGES_MAX_CONCURRENT_PROCESSING must be positive")
	}
	return nil
}

type ImagesCleanupConfig struct {
	Enabled          bool          `env:"IMAGES_CLEANUP_ENABLED" envDefault:"true"`
	Interval         time.Duration `env:"IMAGES_CLEANUP_INTERVAL" envDefault:"15m"`
	PendingTTL       time.Duration `env:"IMAGES_PENDING_TTL" envDefault:"1h"`
	DeletedRetention time.Duration `env:"IMAGES_DELETED_RETENTION" envDefault:"720h"`
	BatchSize        int           `env:"IMAGES_CLEANUP_BATCH_SIZE" envDefault:"100"`
}

func (c ImagesCleanupConfig) validate() error {
	switch {
	case c.Interval <= 0:
		return fmt.Errorf("IMAGES_CLEANUP_INTERVAL must be positive")
	case c.PendingTTL <= 0:
		return fmt.Errorf("IMAGES_PENDING_TTL must be positive")
	case c.DeletedRetention <= 0:
		return fmt.Errorf("IMAGES_DELETED_RETENTION must be positive")
	case c.BatchSize <= 0:
		return fmt.Errorf("IMAGES_CLEANUP_BATCH_SIZE must be positive")
	}
	return nil
}
