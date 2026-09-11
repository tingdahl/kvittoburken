package publicclouds

import (
	"fmt"
	"sort"
)

type Provider struct {
	Name         string
	Init         func() error
	RunBootstrap func()
}

var registeredProviders = make(map[string]Provider)

// Register registers a cloud backend provider.
func Register(p Provider) {
	registeredProviders[p.Name] = p
}

// Get returns the registered Provider with the given name if present.
func Get(name string) (Provider, bool) {
	p, ok := registeredProviders[name]
	return p, ok
}

// AvailableProviders returns a sorted list of registered backend provider names.
func AvailableProviders() []string {
	var names []string
	for name := range registeredProviders {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// InitBackend initializes the specified cloud backend if compiled in.
func InitBackend(name string) error {
	p, ok := registeredProviders[name]
	if !ok {
		return fmt.Errorf("backend provider %q is not compiled into this binary (available in this build: %v)", name, AvailableProviders())
	}
	return p.Init()
}

// RunBootstrap runs the bootstrap routine for the specified cloud provider.
func RunBootstrap(name string) error {
	p, ok := registeredProviders[name]
	if !ok {
		return fmt.Errorf("backend provider %q is not compiled into this binary (available in this build: %v)", name, AvailableProviders())
	}
	if p.RunBootstrap == nil {
		return fmt.Errorf("backend provider %q does not provide a bootstrap routine", name)
	}
	p.RunBootstrap()
	return nil
}
