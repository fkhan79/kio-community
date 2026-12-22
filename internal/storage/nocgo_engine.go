//go:build !cgo

package storage

import "errors"

// New returns an error when compiled without CGo because KIO requires the Rust kio-engine staticlib.
func New(_ string) (Backend, error) {
	return nil, errors.New("kio-engine requires CGO_ENABLED=1")
}

// NewCGoEngine returns an error when compiled without CGo.
func NewCGoEngine(_ string) (Backend, error) {
	return nil, errors.New("kio-engine requires CGO_ENABLED=1")
}
