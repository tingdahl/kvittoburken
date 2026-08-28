package publicclouds

import (
	"testing"
)

func TestRegistry_AvailableProviders(t *testing.T) {
	providers := AvailableProviders()
	if len(providers) == 0 {
		t.Fatalf("Expected at least one backend provider to be registered")
	}

	for _, name := range providers {
		p, ok := Get(name)
		if !ok {
			t.Errorf("Expected provider %q to be found with Get()", name)
		}
		if p.Name != name {
			t.Errorf("Expected provider name %q, got %q", name, p.Name)
		}
		if p.Init == nil {
			t.Errorf("Expected provider %q to have non-nil Init function", name)
		}
	}
}

func TestRegistry_UnknownProvider(t *testing.T) {
	err := InitBackend("non_existent_cloud_backend")
	if err == nil {
		t.Errorf("Expected error for non-existent backend, got nil")
	}
}
