package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func generateTestKeypair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	return pub, priv
}

func signLicenseBytes(t *testing.T, priv ed25519.PrivateKey, claims Claims) []byte {
	t.Helper()
	rawPayload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	sig := ed25519.Sign(priv, rawPayload)
	signed := SignedLicense{
		Version:   SupportedLicenseVersion,
		Payload:   base64.StdEncoding.EncodeToString(rawPayload),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	out, err := json.Marshal(signed)
	if err != nil {
		t.Fatalf("marshal signed license: %v", err)
	}
	return out
}

func writeLicenseFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write license file: %v", err)
	}
	return path
}

func TestCommunityRegistryReturns402(t *testing.T) {
	reg := NewRegistry()
	if reg.Edition() != "community" {
		t.Fatalf("Edition() = %q, want community", reg.Edition())
	}
	if reg.IsEnabled("sso") {
		t.Fatal("IsEnabled(sso) = true, want false")
	}

	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	handler := reg.RequireFeature("replication", next)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/enterprise/replication", nil))

	if called {
		t.Fatal("protected handler must not execute in community edition")
	}
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("status = %d, want 402", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var body EnterpriseRequiredResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if body.Error != "enterprise_feature_required" ||
		body.Feature != "replication" ||
		body.CurrentTier != "community" ||
		body.Message != EnterpriseRequiredMessage ||
		body.UpgradeURL != EnterpriseUpgradeURL {
		t.Fatalf("unexpected body: %+v", body)
	}
}

func TestNoLicenseDefaultsToCommunity(t *testing.T) {
	pub, _ := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	if got := mgr.Tier(); got != TierCommunity {
		t.Fatalf("Tier() = %q, want %q", got, TierCommunity)
	}
	if mgr.Claims() != nil {
		t.Fatalf("Claims() = %+v, want nil", mgr.Claims())
	}
	if mgr.HasFeature("audit_logs") {
		t.Fatal("HasFeature(audit_logs) = true, want false")
	}

	// Empty path resets cleanly to community.
	if err := mgr.LoadFile(""); err != nil {
		t.Fatalf("LoadFile(\"\"): %v", err)
	}
	if got := mgr.Tier(); got != TierCommunity {
		t.Fatalf("Tier() after empty LoadFile = %q, want %q", got, TierCommunity)
	}

	// Default constructor with embedded key also defaults cleanly to community.
	defaultMgr, err := NewManager()
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if defaultMgr.Tier() != TierCommunity || defaultMgr.HasFeature("audit_logs") {
		t.Fatalf("default manager unexpected state: tier=%q", defaultMgr.Tier())
	}
}

func TestValidEnterpriseLicenseAndHotReload(t *testing.T) {
	pub, priv := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	fixedNow := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	mgr.now = func() time.Time { return fixedNow }

	claims1 := Claims{
		LicenseID: "lic-001",
		Customer:  "Acme Corp",
		Product:   "kio",
		Tier:      "enterprise",
		Features:  []string{"audit_logs", "kms"},
		IssuedAt:  fixedNow.Add(-24 * time.Hour),
		ExpiresAt: fixedNow.Add(30 * 24 * time.Hour),
	}
	licPath1 := writeLicenseFile(t, "ent1.lic", signLicenseBytes(t, priv, claims1))
	if err := mgr.LoadFile(licPath1); err != nil {
		t.Fatalf("LoadFile(ent1): %v", err)
	}

	if got := mgr.Tier(); got != TierEnterprise {
		t.Fatalf("Tier() = %q, want %q", got, TierEnterprise)
	}
	if !mgr.HasFeature("audit_logs") || !mgr.HasFeature("kms") {
		t.Fatal("expected audit_logs and kms features to be enabled")
	}
	if mgr.HasFeature("sso") {
		t.Fatal("expected sso feature to be disabled")
	}
	gotClaims := mgr.Claims()
	if gotClaims == nil || gotClaims.LicenseID != "lic-001" || gotClaims.Customer != "Acme Corp" {
		t.Fatalf("unexpected Claims(): %+v", gotClaims)
	}
	// Mutating returned Claims copy must not affect internal state.
	gotClaims.Features[0] = "mutated"
	if !mgr.HasFeature("audit_logs") {
		t.Fatal("mutating returned Claims must not affect Manager state")
	}

	// Hot-reload a second valid license adding "sso".
	claims2 := Claims{
		LicenseID: "lic-002",
		Customer:  "Acme Corp",
		Product:   "kio",
		Tier:      "enterprise",
		Features:  []string{"audit_logs", "kms", "sso"},
		IssuedAt:  fixedNow,
		ExpiresAt: fixedNow.Add(365 * 24 * time.Hour),
	}
	licPath2 := writeLicenseFile(t, "ent2.lic", signLicenseBytes(t, priv, claims2))
	if err := mgr.LoadFile(licPath2); err != nil {
		t.Fatalf("LoadFile(ent2): %v", err)
	}
	if !mgr.HasFeature("sso") {
		t.Fatal("expected sso feature after hot-reload")
	}
	if got := mgr.Claims(); got == nil || got.LicenseID != "lic-002" {
		t.Fatalf("expected license_id lic-002 after hot-reload, got %+v", got)
	}
}

func TestTamperedPayloadRejected(t *testing.T) {
	pub, priv := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	claims := Claims{
		LicenseID: "lic-tamper",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	data := signLicenseBytes(t, priv, claims)

	var signed SignedLicense
	if err := json.Unmarshal(data, &signed); err != nil {
		t.Fatalf("unmarshal signed: %v", err)
	}
	rawPayload, err := base64.StdEncoding.DecodeString(signed.Payload)
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	// Flip a single byte in the raw decoded payload without re-signing.
	rawPayload[len(rawPayload)-1] ^= 0x01
	signed.Payload = base64.StdEncoding.EncodeToString(rawPayload)
	tampered, err := json.Marshal(signed)
	if err != nil {
		t.Fatalf("marshal tampered: %v", err)
	}

	path := writeLicenseFile(t, "tampered.lic", tampered)
	err = mgr.LoadFile(path)
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("LoadFile(tampered) err = %v, want ErrInvalidSignature", err)
	}
	if mgr.Tier() != TierCommunity || mgr.HasFeature("audit_logs") {
		t.Fatal("manager must remain community after tampered license rejection")
	}
}

func TestExpiredLicenseRejected(t *testing.T) {
	pub, priv := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	fixedNow := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	mgr.now = func() time.Time { return fixedNow }

	expiredClaims := Claims{
		LicenseID: "lic-expired",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		IssuedAt:  fixedNow.Add(-48 * time.Hour),
		ExpiresAt: fixedNow.Add(-1 * time.Second),
	}
	path := writeLicenseFile(t, "expired.lic", signLicenseBytes(t, priv, expiredClaims))
	err = mgr.LoadFile(path)
	if !errors.Is(err, ErrLicenseExpired) {
		t.Fatalf("LoadFile(expired) err = %v, want ErrLicenseExpired", err)
	}
	if mgr.Tier() != TierCommunity || mgr.HasFeature("audit_logs") {
		t.Fatal("manager must remain community after expired license rejection")
	}

	// Load valid license, then advance clock past expires_at.
	validClaims := Claims{
		LicenseID: "lic-soon-expired",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		IssuedAt:  fixedNow,
		ExpiresAt: fixedNow.Add(1 * time.Hour),
	}
	validPath := writeLicenseFile(t, "valid.lic", signLicenseBytes(t, priv, validClaims))
	if err := mgr.LoadFile(validPath); err != nil {
		t.Fatalf("LoadFile(valid): %v", err)
	}
	if mgr.Tier() != TierEnterprise || !mgr.HasFeature("audit_logs") {
		t.Fatal("expected valid license to be active before expiry")
	}

	mgr.mu.Lock()
	mgr.now = func() time.Time { return fixedNow.Add(2 * time.Hour) }
	mgr.mu.Unlock()

	if mgr.Tier() != TierCommunity {
		t.Fatalf("Tier() after expiry = %q, want %q", mgr.Tier(), TierCommunity)
	}
	if mgr.HasFeature("audit_logs") {
		t.Fatal("HasFeature(audit_logs) after expiry = true, want false")
	}
	if mgr.Claims() != nil {
		t.Fatal("Claims() after expiry must be nil")
	}
}

func TestRequireFeatureMiddleware(t *testing.T) {
	pub, priv := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	// 1. Community tier -> 402 Payment Required.
	called := false
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	mgr.RequireFeature("audit_logs")(okHandler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/audit", nil))
	if called {
		t.Fatal("handler must not run on community tier")
	}
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("community status = %d, want 402", rec.Code)
	}
	var resp EnterpriseRequiredResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid 402 JSON: %v", err)
	}
	if resp.Error != "enterprise_feature_required" ||
		resp.Feature != "audit_logs" ||
		resp.CurrentTier != "community" ||
		resp.Message != "Upgrade to KIO Enterprise by AtlasCore Soft" ||
		resp.UpgradeURL != "/console/license" {
		t.Fatalf("unexpected 402 response: %+v", resp)
	}

	// 2. Enterprise tier with audit_logs -> 200 OK.
	entClaims := Claims{
		LicenseID: "lic-mw",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	if err := mgr.LoadBytes(signLicenseBytes(t, priv, entClaims)); err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}

	called = false
	rec = httptest.NewRecorder()
	mgr.RequireFeature("audit_logs")(okHandler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/audit", nil))
	if !called {
		t.Fatal("handler must execute when feature is licensed")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("enterprise status = %d, want 200", rec.Code)
	}

	// 3. Enterprise tier missing requested feature -> 402 with current_tier "enterprise".
	called = false
	rec = httptest.NewRecorder()
	mgr.RequireFeature("sso")(okHandler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kio/api/v1/sso", nil))
	if called {
		t.Fatal("handler must not execute for unlicensed feature")
	}
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("missing feature status = %d, want 402", rec.Code)
	}
	resp = EnterpriseRequiredResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid 402 JSON: %v", err)
	}
	if resp.CurrentTier != "enterprise" || resp.Feature != "sso" {
		t.Fatalf("unexpected 402 response for missing feature: %+v", resp)
	}
}

func TestManagerConcurrentAccessAndHotReload(t *testing.T) {
	pub, priv := generateTestKeypair(t)
	mgr, err := NewManagerWithPublicKey(pub)
	if err != nil {
		t.Fatalf("NewManagerWithPublicKey: %v", err)
	}

	licA := writeLicenseFile(t, "a.lic", signLicenseBytes(t, priv, Claims{
		LicenseID: "a",
		Tier:      "enterprise",
		Features:  []string{"audit_logs"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}))
	licB := writeLicenseFile(t, "b.lic", signLicenseBytes(t, priv, Claims{
		LicenseID: "b",
		Tier:      "enterprise",
		Features:  []string{"audit_logs", "kms"},
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}))

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = mgr.Tier()
				_ = mgr.Claims()
				_ = mgr.HasFeature("audit_logs")
				_ = mgr.HasFeature("kms")
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 50; j++ {
			if j%2 == 0 {
				_ = mgr.LoadFile(licA)
			} else {
				_ = mgr.LoadFile(licB)
			}
		}
	}()

	wg.Wait()
	if mgr.Tier() != TierEnterprise || !mgr.HasFeature("audit_logs") {
		t.Fatalf("unexpected final state: tier=%q", mgr.Tier())
	}
}
