//go:build !enterprise

package license

import "net/http"

type communityRegistry struct{}

// NewRegistry returns the Community edition FeatureRegistry.
func NewRegistry() FeatureRegistry {
	return communityRegistry{}
}

func (communityRegistry) Edition() string {
	return "community"
}

func (communityRegistry) IsEnabled(_ string) bool {
	return false
}

func (communityRegistry) RequireFeature(feature string, _ http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteEnterpriseRequired(w, feature)
	})
}
