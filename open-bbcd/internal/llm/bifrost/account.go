package bifrost

import (
	"context"
	"fmt"

	"github.com/maximhq/bifrost/core/schemas"
)

// account is the in-memory Bifrost Account: exactly one provider and at most
// one key, both read from env at boot (config.LLMConfig). Nothing is
// persisted and no Bifrost config file is read.
type account struct {
	provider schemas.ModelProvider
	apiKey   string
	baseURL  string

	// 0 keeps Bifrost's defaults (300 s request, 120 s stream idle).
	requestTimeoutSeconds    int
	streamIdleTimeoutSeconds int

	// Bifrost's dialer refuses an endpoint that resolves to an RFC 1918
	// address (10/8, 172.16/12, 192.168/16) unless this is set; loopback is
	// always allowed and link-local always refused. The refusal surfaces as
	// "failed to execute HTTP request to provider API" with status 502.
	allowPrivateNetwork bool
}

func (a *account) GetConfiguredProviders() ([]schemas.ModelProvider, error) {
	return []schemas.ModelProvider{a.provider}, nil
}

// GetKeysForProvider returns no keys when the key is unset; Generate fails
// before sending any request in that case.
func (a *account) GetKeysForProvider(_ context.Context, p schemas.ModelProvider) ([]schemas.Key, error) {
	if p != a.provider || a.apiKey == "" {
		return nil, nil
	}
	return []schemas.Key{{
		ID:   "openbbc-" + string(a.provider),
		Name: "openbbc",
		// Literal value: schemas.NewSecretVar would treat env./vault.
		// prefixes as references.
		Value: schemas.SecretVar{Val: a.apiKey},
		// An empty whitelist allows no model at all.
		Models: schemas.WhiteList{"*"},
		Weight: 1,
	}}, nil
}

func (a *account) GetConfigForProvider(p schemas.ModelProvider) (*schemas.ProviderConfig, error) {
	if p != a.provider {
		return nil, fmt.Errorf("bifrost: provider %q is not configured", p)
	}
	nc := schemas.DefaultNetworkConfig
	nc.BaseURL = a.baseURL
	nc.AllowPrivateNetwork = a.allowPrivateNetwork
	if a.requestTimeoutSeconds > 0 {
		nc.DefaultRequestTimeoutInSeconds = a.requestTimeoutSeconds
	}
	if a.streamIdleTimeoutSeconds > 0 {
		nc.StreamIdleTimeoutInSeconds = a.streamIdleTimeoutSeconds
	}
	return &schemas.ProviderConfig{
		NetworkConfig: nc,
		ConcurrencyAndBufferSize: schemas.ConcurrencyAndBufferSize{
			Concurrency: schemas.DefaultConcurrency,
			BufferSize:  schemas.DefaultBufferSize,
		},
	}, nil
}
