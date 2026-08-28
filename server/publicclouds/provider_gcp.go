//go:build gcp || backend_gcp || (!scaleway && !backend_scaleway && !gcp && !backend_gcp)

package publicclouds

import (
	"bokforing/publicclouds/gcp"
)

func init() {
	Register(Provider{
		Name:         gcp.ProviderName,
		Init:         gcp.Init,
		RunBootstrap: gcp.RunBootstrap,
	})
}
