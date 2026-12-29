package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Supported OSS / S3-compatible provider identifiers for Notes synchronization.
const (
	OSSProviderAliyun     = "aliyun-oss"
	OSSProviderAWSS3      = "aws-s3"
	OSSProviderTencentCOS = "tencent-cos"
	OSSProviderCloudflare = "cloudflare-r2"
	OSSProviderMinIO      = "minio-custom"
)

// OSSSyncConfig stores object-storage synchronization configuration for native Markdown & encrypted notes.
type OSSSyncConfig struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`          // "aliyun-oss", "aws-s3", "tencent-cos", "cloudflare-r2", "minio-custom"
	Endpoint        string `json:"endpoint"`          // e.g. "oss-cn-hangzhou.aliyuncs.com" or "https://s3.ap-southeast-1.amazonaws.com"
	Region          string `json:"region"`            // e.g. "cn-hangzhou", "ap-southeast-1", "auto"
	Bucket          string `json:"bucket"`            // target bucket name
	Prefix          string `json:"prefix"`            // key prefix, e.g. "myl4uncher/notes/"
	AccessKeyID     string `json:"access_key_id"`     // AK
	SecretAccessKey string `json:"secret_access_key"` // SK
	PathStyle       bool   `json:"path_style"`        // true for IP/MinIO; false for virtual-hosted OSS/COS/S3
	AutoSync        bool   `json:"auto_sync"`         // sync automatically on note changes / startup
	SyncIntervalMin int    `json:"sync_interval_min"` // periodic background sync interval in minutes
}

// DefaultOSSSyncConfig returns the default reserved OSS sync settings.
func DefaultOSSSyncConfig() OSSSyncConfig {
	return OSSSyncConfig{
		Enabled:         false,
		Provider:        OSSProviderAliyun,
		Region:          "cn-hangzhou",
		Prefix:          "myl4uncher/notes/",
		PathStyle:       false,
		AutoSync:        false,
		SyncIntervalMin: 15,
	}
}

// OSSSyncReport summarizes a synchronization or dry-run execution.
type OSSSyncReport struct {
	UploadedFiles   int
	DownloadedFiles int
	SkippedFiles    int
	SyncedAt        time.Time
	Message         string
}

// NotesOSSSyncDriver defines the reserved pluggable object-storage synchronization contract
// for pushing and pulling native Markdown (.md) and encrypted (.md.enc) notes trees.
type NotesOSSSyncDriver interface {
	Name() string
	ValidateConfig(cfg OSSSyncConfig) error
	TestConnection(ctx context.Context, cfg OSSSyncConfig) error
	SyncNotes(ctx context.Context, cfg OSSSyncConfig, localNotesDir string) (OSSSyncReport, error)
}

var (
	ossDriverMu      sync.RWMutex
	defaultOSSDriver NotesOSSSyncDriver
)

// RegisterDefaultOSSSyncDriver registers a concrete NotesOSSSyncDriver implementation at runtime.
func RegisterDefaultOSSSyncDriver(drv NotesOSSSyncDriver) {
	ossDriverMu.Lock()
	defaultOSSDriver = drv
	ossDriverMu.Unlock()
}

// CurrentOSSSyncDriver returns the currently registered NotesOSSSyncDriver, or nil if only the reserved interface stub is active.
func CurrentOSSSyncDriver() NotesOSSSyncDriver {
	ossDriverMu.RLock()
	defer ossDriverMu.RUnlock()
	return defaultOSSDriver
}

// ErrOSSDriverNotBound indicates configuration passed validation and endpoint precheck,
// while concrete cloud transport awaits a registered NotesOSSSyncDriver implementation.
var ErrOSSDriverNotBound = errors.New("oss sync interface reserved: configuration validated (no transport driver bound yet)")

// ValidateOSSSyncConfig checks required OSS configuration fields and normalizes endpoint syntax.
func ValidateOSSSyncConfig(cfg OSSSyncConfig) error {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return errors.New("endpoint is required")
	}
	if strings.TrimSpace(cfg.Bucket) == "" {
		return errors.New("bucket is required")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" {
		return errors.New("access_key_id is required")
	}
	if strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return errors.New("secret_access_key is required")
	}
	_, _, err := resolveOSSEndpointHostPort(cfg.Endpoint)
	return err
}

func resolveOSSEndpointHostPort(rawEndpoint string) (host, port string, err error) {
	ep := strings.TrimSpace(rawEndpoint)
	if ep == "" {
		return "", "", errors.New("empty endpoint")
	}
	if !strings.Contains(ep, "://") {
		ep = "https://" + ep
	}
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("invalid endpoint %q", rawEndpoint)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return "", "", fmt.Errorf("unsupported endpoint scheme %q (expected http or https)", u.Scheme)
	}
	h := u.Hostname()
	p := u.Port()
	if p == "" {
		if strings.EqualFold(u.Scheme, "http") {
			p = "80"
		} else {
			p = "443"
		}
	}
	if h == "" {
		return "", "", fmt.Errorf("invalid endpoint host %q", rawEndpoint)
	}
	return h, p, nil
}

// TestOrValidateOSSSync runs NotesOSSSyncDriver.TestConnection if a driver is registered,
// or validates fields and optionally verifies TCP reachability of the configured endpoint.
func TestOrValidateOSSSync(ctx context.Context, cfg OSSSyncConfig, dialCheck bool) error {
	if err := ValidateOSSSyncConfig(cfg); err != nil {
		return err
	}
	if drv := CurrentOSSSyncDriver(); drv != nil {
		if err := drv.ValidateConfig(cfg); err != nil {
			return err
		}
		return drv.TestConnection(ctx, cfg)
	}
	if dialCheck {
		host, port, err := resolveOSSEndpointHostPort(cfg.Endpoint)
		if err != nil {
			return err
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
		if err != nil {
			return fmt.Errorf("endpoint %s:%s unreachable: %w", host, port, err)
		}
		_ = conn.Close()
	}
	return ErrOSSDriverNotBound
}
