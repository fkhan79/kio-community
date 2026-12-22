package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// TierCommunity is the default tier when no valid license file is loaded.
	TierCommunity = "community"
	// TierEnterprise is the paid tier enabled by a valid Enterprise .lic file.
	TierEnterprise = "enterprise"
	// SupportedLicenseVersion is the schema version accepted by this verifier.
	SupportedLicenseVersion = 1

	// EmbeddedPublicKeyBase64 is AtlasCore Soft's base64-encoded Ed25519 public key (32 bytes)
	// used for offline verification of `.lic` files produced by kio-keygen.
	// Replace this placeholder with AtlasCore Soft's production base64 public key before release.
	EmbeddedPublicKeyBase64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
)

var (
	ErrInvalidLicense     = errors.New("license: invalid license format")
	ErrUnsupportedVersion = errors.New("license: unsupported license version")
	ErrInvalidSignature   = errors.New("license: invalid Ed25519 signature")
	ErrLicenseExpired     = errors.New("license: license has expired")
	ErrInvalidPublicKey   = errors.New("license: invalid Ed25519 public key")
)

// FeatureRegistry defines the paywall seam between Community and Enterprise builds.
type FeatureRegistry interface {
	Edition() string
	IsEnabled(feature string) bool
	RequireFeature(feature string, next http.Handler) http.Handler
}

// SignedLicense is the JSON envelope stored in offline `.lic` files produced by kio-keygen.
type SignedLicense struct {
	Version   int    `json:"version"`
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

// Claims holds the decoded, signature-verified license metadata.
type Claims struct {
	LicenseID  string    `json:"license_id,omitempty"`
	Customer   string    `json:"customer,omitempty"`
	Product    string    `json:"product,omitempty"`
	Tier       string    `json:"tier"`
	Features   []string  `json:"features"`
	IssuedAt   time.Time `json:"issued_at,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	MaxNodes   int       `json:"max_nodes,omitempty"`
	MaxStorage int64     `json:"max_storage_bytes,omitempty"`
}

// Manager verifies and holds the active offline license in a thread-safe manner.
// It defaults cleanly to the community tier when no license file is configured.
type Manager struct {
	mu       sync.RWMutex
	pubKey   ed25519.PublicKey
	claims   *Claims
	features map[string]struct{}
	now      func() time.Time
}

// NewManager creates a Manager configured with AtlasCore Soft's embedded Ed25519 public key.
// It performs no network calls and defaults to the community tier.
func NewManager() (*Manager, error) {
	return NewManagerFromBase64Key(EmbeddedPublicKeyBase64)
}

// NewManagerFromBase64Key creates a Manager using a base64-encoded Ed25519 public key.
func NewManagerFromBase64Key(pubKeyBase64 string) (*Manager, error) {
	rawKey, err := decodeBase64(strings.TrimSpace(pubKeyBase64))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPublicKey, err)
	}
	return NewManagerWithPublicKey(ed25519.PublicKey(rawKey))
}

// NewManagerWithPublicKey creates a Manager using a raw 32-byte Ed25519 public key.
func NewManagerWithPublicKey(pubKey ed25519.PublicKey) (*Manager, error) {
	if len(pubKey) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidPublicKey, len(pubKey), ed25519.PublicKeySize)
	}
	keyCopy := make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(keyCopy, pubKey)
	return &Manager{
		pubKey: keyCopy,
		now:    time.Now,
	}, nil
}

// LoadFile reads, verifies, and atomically activates a `.lic` file without requiring a restart.
// Passing an empty path resets the manager cleanly to the community tier.
func (m *Manager) LoadFile(path string) error {
	if strings.TrimSpace(path) == "" {
		m.mu.Lock()
		m.claims = nil
		m.features = nil
		m.mu.Unlock()
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return m.LoadBytes(data)
}

// LoadBytes parses, verifies the Ed25519 signature over the decoded raw payload bytes,
// validates expiration, and atomically activates the license claims on success.
// On error, the previously active license state is left unchanged.
func (m *Manager) LoadBytes(data []byte) error {
	var signed SignedLicense
	if err := json.Unmarshal(data, &signed); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidLicense, err)
	}
	if signed.Version != SupportedLicenseVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedVersion, signed.Version)
	}

	rawPayload, err := decodeBase64(strings.TrimSpace(signed.Payload))
	if err != nil || len(rawPayload) == 0 {
		return fmt.Errorf("%w: invalid payload encoding", ErrInvalidLicense)
	}
	sig, err := decodeBase64(strings.TrimSpace(signed.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}

	m.mu.RLock()
	pubKey := m.pubKey
	nowFn := m.now
	m.mu.RUnlock()

	// Verify signature strictly over decoded raw payload bytes before parsing claims.
	if !ed25519.Verify(pubKey, rawPayload, sig) {
		return ErrInvalidSignature
	}

	var claims Claims
	if err := json.Unmarshal(rawPayload, &claims); err != nil {
		return fmt.Errorf("%w: invalid claims payload: %v", ErrInvalidLicense, err)
	}
	claims.Tier = strings.ToLower(strings.TrimSpace(claims.Tier))
	if claims.Tier == "" {
		return fmt.Errorf("%w: missing tier", ErrInvalidLicense)
	}
	if claims.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: missing expires_at", ErrInvalidLicense)
	}

	if !nowFn().Before(claims.ExpiresAt) {
		return ErrLicenseExpired
	}

	featureSet := make(map[string]struct{}, len(claims.Features))
	normalizedFeatures := make([]string, 0, len(claims.Features))
	for _, f := range claims.Features {
		norm := normalizeFeature(f)
		if norm == "" {
			continue
		}
		if _, exists := featureSet[norm]; !exists {
			featureSet[norm] = struct{}{}
			normalizedFeatures = append(normalizedFeatures, norm)
		}
	}
	claims.Features = normalizedFeatures

	m.mu.Lock()
	// Re-check expiration under write lock if clock advanced.
	if !m.now().Before(claims.ExpiresAt) {
		m.mu.Unlock()
		return ErrLicenseExpired
	}
	claimsCopy := claims
	m.claims = &claimsCopy
	m.features = featureSet
	m.mu.Unlock()

	return nil
}

// Tier returns the active license tier, defaulting to "community" when no valid
// unexpired license is loaded.
func (m *Manager) Tier() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.claims == nil || !m.now().Before(m.claims.ExpiresAt) {
		return TierCommunity
	}
	return m.claims.Tier
}

// Claims returns a deep copy of the active verified claims, or nil if no valid
// unexpired license is loaded.
func (m *Manager) Claims() *Claims {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.claims == nil || !m.now().Before(m.claims.ExpiresAt) {
		return nil
	}
	c := *m.claims
	c.Features = append([]string(nil), m.claims.Features...)
	return &c
}

// HasFeature reports whether the named feature is enabled by the active, unexpired license.
func (m *Manager) HasFeature(feature string) bool {
	norm := normalizeFeature(feature)
	if norm == "" {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.claims == nil || !m.now().Before(m.claims.ExpiresAt) {
		return false
	}
	_, ok := m.features[norm]
	return ok
}

// Registry returns a FeatureRegistry adapter backed by this Manager.
func (m *Manager) Registry() FeatureRegistry {
	return managerRegistry{m: m}
}

type managerRegistry struct {
	m *Manager
}

func (r managerRegistry) Edition() string {
	if r.m == nil {
		return TierCommunity
	}
	return r.m.Tier()
}

func (r managerRegistry) IsEnabled(feature string) bool {
	if r.m == nil {
		return false
	}
	return r.m.HasFeature(feature)
}

func (r managerRegistry) RequireFeature(feature string, next http.Handler) http.Handler {
	if r.m == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			WriteEnterpriseRequiredWithTier(w, feature, TierCommunity)
		})
	}
	return r.m.RequireFeature(feature)(next)
}

func normalizeFeature(feature string) string {
	return strings.ToLower(strings.TrimSpace(feature))
}

func decodeBase64(s string) ([]byte, error) {
	if s == "" {
		return nil, errors.New("empty base64 string")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}
