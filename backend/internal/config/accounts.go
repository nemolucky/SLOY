package config

import (
	"fmt"
	"time"
)

type AccountsConfig struct {
	DeletionGracePeriod time.Duration `env:"ACCOUNTS_DELETION_GRACE_PERIOD" envDefault:"168h"`
}

func (c AccountsConfig) validate() error {
	if c.DeletionGracePeriod <= 0 {
		return fmt.Errorf("ACCOUNTS_DELETION_GRACE_PERIOD must be positive")
	}
	return nil
}
