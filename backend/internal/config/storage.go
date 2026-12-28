package config

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7/pkg/s3utils"
)

type S3Config struct {
	Endpoint         string        `env:"S3_ENDPOINT" envDefault:"localhost:9000"`
	AccessKey        string        `env:"S3_ACCESS_KEY"`
	SecretKey        string        `env:"S3_SECRET_KEY"`
	TLS              bool          `env:"S3_TLS" envDefault:"false"`
	Bucket           string        `env:"S3_BUCKET" envDefault:"sloy-images"`
	AutoCreateBucket bool          `env:"S3_AUTO_CREATE_BUCKET" envDefault:"false"`
	OperationTimeout time.Duration `env:"S3_OPERATION_TIMEOUT" envDefault:"15s"`
}

func (c S3Config) validate(production bool) error {
	if !validS3Endpoint(c.Endpoint) {
		return errors.New("S3_ENDPOINT must be a host or host:port without a scheme or path")
	}
	if strings.TrimSpace(c.AccessKey) == "" || strings.TrimSpace(c.SecretKey) == "" {
		return errors.New("S3_ACCESS_KEY and S3_SECRET_KEY are required")
	}
	if err := s3utils.CheckValidBucketNameStrict(c.Bucket); err != nil {
		return errors.New("S3_BUCKET must be a valid S3 bucket name")
	}
	if c.OperationTimeout <= 0 {
		return errors.New("S3_OPERATION_TIMEOUT must be positive")
	}
	if production && c.AutoCreateBucket {
		return errors.New("S3_AUTO_CREATE_BUCKET must be false in production")
	}
	if production && !c.TLS {
		return errors.New("S3_TLS must be true in production")
	}
	return nil
}

var s3HostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validS3Endpoint(endpoint string) bool {
	if strings.ContainsAny(endpoint, "/?#@") {
		return false
	}
	parsed, err := url.Parse("http://" + endpoint)
	if err != nil || parsed.Host != endpoint || strings.HasSuffix(endpoint, ":") {
		return false
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if host == "" || strings.HasPrefix(endpoint, "[") != (ip != nil && strings.Contains(host, ":")) {
		return false
	}
	if ip == nil {
		name := strings.TrimSuffix(host, ".")
		if len(name) > 253 {
			return false
		}
		for _, label := range strings.Split(name, ".") {
			if !s3HostLabel.MatchString(label) {
				return false
			}
		}
	}
	if port := parsed.Port(); port != "" {
		value, err := strconv.ParseUint(port, 10, 16)
		return err == nil && value > 0
	}
	return true
}
