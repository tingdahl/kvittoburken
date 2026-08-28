//go:build scaleway || backend_scaleway || (!scaleway && !backend_scaleway && !gcp && !backend_gcp)

package publicclouds

import (
	"bokforing/publicclouds/scaleway"
)

func init() {
	Register(Provider{
		Name:         scaleway.ProviderName,
		Init:         scaleway.Init,
		RunBootstrap: scaleway.RunBootstrap,
	})
}
