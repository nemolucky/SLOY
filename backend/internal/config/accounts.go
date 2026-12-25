package config

import (
	"fmt"
	"time"
)

type AccountsConfig struct {
	AnonymizationEnabled   bool          `env:"ACCOUNTS_ANONYMIZATION_ENABLED" envDefault:"true"`
	AnonymizationInterval  time.Duration `env:"ACCOUNTS_ANONYMIZATION_INTERVAL" envDefault:"1h"`
	AnonymizationBatchSize int           `env:"ACCOUNTS_ANONYMIZATION_BATCH_SIZE" envDefault:"100"`
	DeletionGracePeriod    time.Duration `env:"ACCOUNTS_DELETION_GRACE_PERIOD" envDefault:"168h"`
}

func (c AccountsConfig) validate() error {
	if c.DeletionGracePeriod <= 0 {
		return fmt.Errorf("ACCOUNTS_DELETION_GRACE_PERIOD must be positive")
	}
	if c.AnonymizationInterval <= 0 {
		return fmt.Errorf("ACCOUNTS_ANONYMIZATION_INTERVAL must be positive")
	}
	if c.AnonymizationBatchSize <= 0 {
		return fmt.Errorf("ACCOUNTS_ANONYMIZATION_BATCH_SIZE must be positive")
	}
	return nil
}
