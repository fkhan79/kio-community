package license

import (
	"encoding/json"
	"net/http"
)

const (
	// EnterpriseRequiredMessage is the user-facing upgrade prompt returned in HTTP 402 responses.
	EnterpriseRequiredMessage = "Upgrade to KIO Enterprise by AtlasCore Soft"
	// EnterpriseUpgradeURL is the console route where administrators can upload a license.
	EnterpriseUpgradeURL = "/console/license"
)

// EnterpriseRequiredResponse is the standard HTTP 402 Payment Required JSON body.
type EnterpriseRequiredResponse struct {
	Error       string `json:"error"`
	Feature     string `json:"feature"`
	CurrentTier string `json:"current_tier"`
	Message     string `json:"message"`
	UpgradeURL  string `json:"upgrade_url"`
}

// WriteEnterpriseRequired writes the standard HTTP 402 Payment Required JSON payload
// assuming the caller is running on the community tier.
func WriteEnterpriseRequired(w http.ResponseWriter, feature string) {
	WriteEnterpriseRequiredWithTier(w, feature, TierCommunity)
}

// WriteEnterpriseRequiredWithTier writes the standard HTTP 402 Payment Required JSON payload
// with the specified active tier.
func WriteEnterpriseRequiredWithTier(w http.ResponseWriter, feature, currentTier string) {
	if currentTier == "" {
		currentTier = TierCommunity
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusPaymentRequired)
	_ = json.NewEncoder(w).Encode(EnterpriseRequiredResponse{
		Error:       "enterprise_feature_required",
		Feature:     feature,
		CurrentTier: currentTier,
		Message:     EnterpriseRequiredMessage,
		UpgradeURL:  EnterpriseUpgradeURL,
	})
}

// RequireFeature returns HTTP middleware that allows the request only when the active,
// unexpired license grants the requested feature. Otherwise it responds with HTTP 402
// Payment Required and the standard Enterprise upgrade JSON payload.
func (m *Manager) RequireFeature(feature string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if m != nil && m.HasFeature(feature) {
				next.ServeHTTP(w, r)
				return
			}
			tier := TierCommunity
			if m != nil {
				tier = m.Tier()
			}
			WriteEnterpriseRequiredWithTier(w, feature, tier)
		})
	}
}
