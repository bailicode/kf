package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bailicode/kf/internal/syntax"
)

const (
	acceptAggV2      = "application/json;g=apidiscovery.k8s.io;v=v2;as=APIGroupDiscoveryList"
	acceptAggV2Beta1 = "application/json;g=apidiscovery.k8s.io;v=v2beta1;as=APIGroupDiscoveryList"
)

// Fetcher retrieves API resource discovery metadata from a Kubernetes API server.
type Fetcher struct {
	BaseURL string
	Client  *http.Client
}

// FetchResult returns the fetched snapshot plus any non-fatal degradation warnings.
type FetchResult struct {
	Snapshot    CacheSnapshot
	NotModified bool
	Warnings    []string
}

type aggGroupDiscoveryList struct {
	Kind       string              `json:"kind"`
	APIVersion string              `json:"apiVersion"`
	Items      []aggGroupDiscovery `json:"items"`
}

type aggGroupDiscovery struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Versions []aggVersionDiscovery `json:"versions"`
}

type aggVersionDiscovery struct {
	Version   string                 `json:"version"`
	Freshness string                 `json:"freshness"`
	Resources []aggResourceDiscovery `json:"resources"`
}

type aggResourceDiscovery struct {
	Resource         string   `json:"resource"`
	SingularResource string   `json:"singularResource"`
	Scope            string   `json:"scope"`
	ShortNames       []string `json:"shortNames"`
	Verbs            []string `json:"verbs"`
	ResponseKind     struct {
		Group   string `json:"group"`
		Version string `json:"version"`
		Kind    string `json:"kind"`
	} `json:"responseKind"`
}

type legacyAPIVersions struct {
	Versions []string `json:"versions"`
}

type legacyAPIGroupList struct {
	Groups []struct {
		Name             string `json:"name"`
		PreferredVersion struct {
			GroupVersion string `json:"groupVersion"`
			Version      string `json:"version"`
		} `json:"preferredVersion"`
	} `json:"groups"`
}

type legacyAPIResourceList struct {
	GroupVersion string `json:"groupVersion"`
	Resources    []struct {
		Name         string   `json:"name"`
		SingularName string   `json:"singularName"`
		Namespaced   bool     `json:"namespaced"`
		Kind         string   `json:"kind"`
		ShortNames   []string `json:"shortNames"`
		Verbs        []string `json:"verbs"`
	} `json:"resources"`
}

// Fetch negotiates Aggregated Discovery v2, then v2beta1, and falls back to legacy per-group discovery.
func (f *Fetcher) Fetch(ctx context.Context, clusterKey string, prev *CacheSnapshot) (FetchResult, error) {
	if f.Client == nil {
		f.Client = http.DefaultClient
	}
	base := strings.TrimRight(f.BaseURL, "/")
	if base == "" {
		return FetchResult{}, fmt.Errorf("discovery base URL is empty")
	}

	var prevCoreETag, prevAPIsETag string
	if prev != nil {
		prevCoreETag = prev.CoreETag
		prevAPIsETag = prev.APIsETag
	}

	// 1. Try Aggregated Discovery v2 (GA in Kubernetes 1.30).
	if res, ok, err := f.fetchAggregated(ctx, base, clusterKey, acceptAggV2, ProtocolAggregatedV2, prevCoreETag, prevAPIsETag, prev); err == nil && ok {
		return res, nil
	}
	// 2. Try Aggregated Discovery v2beta1 (Kubernetes 1.26 - 1.29).
	if res, ok, err := f.fetchAggregated(ctx, base, clusterKey, acceptAggV2Beta1, ProtocolAggregatedV2Beta1, prevCoreETag, prevAPIsETag, prev); err == nil && ok {
		return res, nil
	}
	// 3. Fallback to legacy per-group discovery (<= Kubernetes 1.25).
	return f.fetchLegacy(ctx, base, clusterKey)
}

func (f *Fetcher) fetchAggregated(ctx context.Context, base, clusterKey, accept, protocol, prevCoreETag, prevAPIsETag string, prev *CacheSnapshot) (FetchResult, bool, error) {
	coreRes, coreETag, core304, coreOK, err := f.getAggEndpoint(ctx, base+"/api", accept, prevCoreETag)
	if err != nil || !coreOK {
		return FetchResult{}, false, err
	}
	apisRes, apisETag, apis304, apisOK, err := f.getAggEndpoint(ctx, base+"/apis", accept, prevAPIsETag)
	if err != nil || !apisOK {
		return FetchResult{}, false, err
	}

	if core304 && apis304 && prev != nil && len(prev.Resources) > 0 {
		updated := *prev
		updated.FetchedAt = time.Now().UTC()
		updated.Protocol = protocol
		return FetchResult{Snapshot: updated, NotModified: true}, true, nil
	}

	var combined []syntax.ResourceInfo
	if core304 && prev != nil {
		for _, r := range prev.Resources {
			if r.Group == "" {
				combined = append(combined, r)
			}
		}
	} else {
		combined = append(combined, coreRes...)
	}

	if apis304 && prev != nil {
		for _, r := range prev.Resources {
			if r.Group != "" {
				combined = append(combined, r)
			}
		}
	} else {
		combined = append(combined, apisRes...)
	}

	return FetchResult{
		Snapshot: CacheSnapshot{
			ClusterKey: clusterKey,
			Protocol:   protocol,
			FetchedAt:  time.Now().UTC(),
			CoreETag:   firstNonEmpty(coreETag, prevCoreETag),
			APIsETag:   firstNonEmpty(apisETag, prevAPIsETag),
			Resources:  combined,
		},
	}, true, nil
}

func (f *Fetcher) getAggEndpoint(ctx context.Context, url, accept, etag string) ([]syntax.ResourceInfo, string, bool, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", false, false, err
	}
	req.Header.Set("Accept", accept)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, "", false, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, true, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", false, false, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, "", false, false, err
	}
	var list aggGroupDiscoveryList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, "", false, false, err
	}
	if list.Kind != "APIGroupDiscoveryList" {
		return nil, "", false, false, nil
	}

	var resources []syntax.ResourceInfo
	for _, g := range list.Items {
		if len(g.Versions) == 0 {
			continue
		}
		// API server orders preferred version first.
		ver := g.Versions[0]
		for _, r := range ver.Resources {
			// Skip subresources (e.g. pods/log, deployments/scale).
			if strings.Contains(r.Resource, "/") {
				continue
			}
			resources = append(resources, syntax.ResourceInfo{
				Group:        g.Metadata.Name,
				Version:      ver.Version,
				Name:         r.Resource,
				SingularName: r.SingularResource,
				Kind:         r.ResponseKind.Kind,
				ShortNames:   r.ShortNames,
				Namespaced:   strings.EqualFold(r.Scope, "Namespaced"),
				Verbs:        r.Verbs,
			})
		}
	}
	return resources, resp.Header.Get("ETag"), false, true, nil
}

func (f *Fetcher) fetchLegacy(ctx context.Context, base, clusterKey string) (FetchResult, error) {
	var warnings []string
	var resources []syntax.ResourceInfo

	// Core /api/v1.
	var coreVers legacyAPIVersions
	if err := f.getJSON(ctx, base+"/api", &coreVers); err != nil {
		return FetchResult{}, fmt.Errorf("legacy discovery /api: %w", err)
	}
	coreVer := "v1"
	if len(coreVers.Versions) > 0 {
		coreVer = coreVers.Versions[0]
	}
	coreList, err := f.fetchLegacyGroupVersion(ctx, base+"/api/"+coreVer, "", coreVer)
	if err != nil {
		return FetchResult{}, fmt.Errorf("legacy discovery /api/%s: %w", coreVer, err)
	}
	resources = append(resources, coreList...)

	// Named groups /apis.
	var groupList legacyAPIGroupList
	if err := f.getJSON(ctx, base+"/apis", &groupList); err != nil {
		warnings = append(warnings, fmt.Sprintf("legacy discovery /apis failed: %v", err))
	} else {
		type gvResult struct {
			items []syntax.ResourceInfo
			warn  string
		}
		results := make([]gvResult, len(groupList.Groups))
		sem := make(chan struct{}, 8)
		var wg sync.WaitGroup

		for i, g := range groupList.Groups {
			gv := g.PreferredVersion.GroupVersion
			ver := g.PreferredVersion.Version
			if gv == "" {
				continue
			}
			wg.Add(1)
			go func(idx int, groupName, groupVersion, version string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				items, fetchErr := f.fetchLegacyGroupVersion(ctx, base+"/apis/"+groupVersion, groupName, version)
				if fetchErr != nil {
					results[idx].warn = fmt.Sprintf("skipping APIService %s: %v", groupVersion, fetchErr)
					return
				}
				results[idx].items = items
			}(i, g.Name, gv, ver)
		}
		wg.Wait()

		for _, r := range results {
			if r.warn != "" {
				warnings = append(warnings, r.warn)
				continue
			}
			resources = append(resources, r.items...)
		}
	}

	return FetchResult{
		Snapshot: CacheSnapshot{
			ClusterKey: clusterKey,
			Protocol:   ProtocolLegacy,
			FetchedAt:  time.Now().UTC(),
			Resources:  resources,
		},
		Warnings: warnings,
	}, nil
}

func (f *Fetcher) fetchLegacyGroupVersion(ctx context.Context, url, group, version string) ([]syntax.ResourceInfo, error) {
	var list legacyAPIResourceList
	if err := f.getJSON(ctx, url, &list); err != nil {
		return nil, err
	}
	var out []syntax.ResourceInfo
	for _, r := range list.Resources {
		if strings.Contains(r.Name, "/") {
			continue
		}
		out = append(out, syntax.ResourceInfo{
			Group:        group,
			Version:      version,
			Name:         r.Name,
			SingularName: r.SingularName,
			Kind:         r.Kind,
			ShortNames:   r.ShortNames,
			Namespaced:   r.Namespaced,
			Verbs:        r.Verbs,
		})
	}
	return out, nil
}

func (f *Fetcher) getJSON(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
