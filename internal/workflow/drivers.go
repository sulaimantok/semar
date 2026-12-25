package workflow

import (
	"context"
	"errors"
	"fmt"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/registry"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

// ErrDriverNotImplemented is returned for provider types without a driver yet.
var ErrDriverNotImplemented = registry.ErrNotImplemented

// ProviderLookup finds registered providers; *store.Store implements it.
type ProviderLookup interface {
	GetProvider(ctx context.Context, id string) (model.Provider, error)
}

// RegisteredDrivers resolves drivers for providers registered in the
// database. The provider is read on every call, so endpoint changes apply
// from the next sync.
type RegisteredDrivers struct {
	Providers ProviderLookup
	// Resolver opens discovery credentials for real providers; without it
	// only fake providers have a driver.
	Resolver *registry.Resolver
}

// Driver implements DriverResolver.
func (r RegisteredDrivers) Driver(ctx context.Context, providerID string) (contract.CloudDriver, model.Provider, error) {
	p, err := r.Providers.GetProvider(ctx, providerID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, model.Provider{}, fmt.Errorf("%w: %s", ErrUnknownProvider, providerID)
	}
	if err != nil {
		return nil, model.Provider{}, err
	}
	var d contract.CloudDriver
	if r.Resolver == nil {
		d, err = registry.New(p)
	} else {
		d, err = r.Resolver.Driver(ctx, p)
	}
	return d, p, err
}
