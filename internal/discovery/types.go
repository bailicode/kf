// Package discovery fetches, caches, and resolves Kubernetes API resources and object names.
package discovery

import (
	"time"

	"github.com/bailicode/kf/internal/syntax"
)

// CacheSnapshot persists discovered resources plus optional ETags for conditional requests.
type CacheSnapshot struct {
	ClusterKey string                `json:"clusterKey"`
	Protocol   string                `json:"protocol"`
	FetchedAt  time.Time             `json:"fetchedAt"`
	CoreETag   string                `json:"coreETag,omitempty"`
	APIsETag   string                `json:"apisETag,omitempty"`
	Resources  []syntax.ResourceInfo `json:"resources"`
}

// Protocol identifiers recorded in CacheSnapshot.
const (
	ProtocolAggregatedV2      = "apidiscovery.k8s.io/v2"
	ProtocolAggregatedV2Beta1 = "apidiscovery.k8s.io/v2beta1"
	ProtocolLegacy            = "legacy-per-group"
)

// ObjectCache persists a short-lived list of object names for one context/namespace/resource.
type ObjectCache struct {
	FetchedAt time.Time `json:"fetchedAt"`
	Names     []string  `json:"names"`
}
