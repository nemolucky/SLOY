package config

import (
	"strings"
	"testing"
	"time"
)

func TestS3Config(t *testing.T) {
	cfg, err := parseAuthTestConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.S3.Bucket != "sloy-images" || cfg.S3.AutoCreateBucket || cfg.S3.OperationTimeout != 15*time.Second {
		t.Fatal("unexpected S3 defaults")
	}
	for _, tc := range []struct {
		name, value, want string
		production        bool
	}{
		{name: "S3_ENDPOINT", value: "minio:9000"},
		{name: "S3_ENDPOINT", value: "[::1]:9000"},
		{name: "S3_ENDPOINT", value: "s3.example.test"},
		{name: "S3_ENDPOINT", value: "https://s3.example.test", want: "S3_ENDPOINT"},
		{name: "S3_ENDPOINT", value: "minio:9000/", want: "S3_ENDPOINT"},
		{name: "S3_ENDPOINT", value: "minio:65536", want: "S3_ENDPOINT"},
		{name: "S3_ENDPOINT", value: "minio..test", want: "S3_ENDPOINT"},
		{name: "S3_ENDPOINT", value: "sensitive-marker@minio:9000", want: "S3_ENDPOINT"},
		{name: "S3_ACCESS_KEY", value: "", want: "S3_ACCESS_KEY"},
		{name: "S3_SECRET_KEY", value: " ", want: "S3_SECRET_KEY"},
		{name: "S3_BUCKET", value: "Invalid_Bucket", want: "S3_BUCKET"},
		{name: "S3_OPERATION_TIMEOUT", value: "-1s", want: "S3_OPERATION_TIMEOUT"},
		{name: "S3_OPERATION_TIMEOUT", value: "0s", want: "S3_OPERATION_TIMEOUT"},
		{name: "S3_AUTO_CREATE_BUCKET", value: "true"},
		{name: "S3_AUTO_CREATE_BUCKET", value: "true", want: "S3_AUTO_CREATE_BUCKET", production: true},
		{name: "S3_TLS", value: "false", want: "S3_TLS", production: true},
		{name: "S3_TLS", value: "true", production: true},
	} {
		t.Run(tc.name+"/"+tc.value, func(t *testing.T) {
			values := map[string]string{tc.name: tc.value}
			if tc.production && tc.name != "S3_TLS" {
				values["S3_TLS"] = "true"
			}
			cfg, err := parseAuthTestConfig(values)
			if err != nil {
				t.Fatal(err)
			}
			err = cfg.S3.validate(tc.production)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) ||
				strings.Contains(err.Error(), "sensitive-marker") ||
				strings.Contains(err.Error(), "s3-test-secret") || strings.Contains(err.Error(), "s3-test-access") {
				t.Fatalf("expected a sanitized %s error", tc.want)
			}
		})
	}
}
