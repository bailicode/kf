package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/bailicode/kf/internal/syntax"
)

// ErrListForbidden indicates the caller lacks list RBAC permission for the target resource.
var ErrListForbidden = errors.New("list forbidden by RBAC")

type objectListResponse struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
	} `json:"items"`
}

// ListObjects fetches object names for a single namespace (or cluster-wide for cluster-scoped resources).
// Uses PartialObjectMetadataList to minimize payload size and support arbitrary CRDs.
func (f *Fetcher) ListObjects(ctx context.Context, res syntax.ResourceInfo, namespace string) ([]string, error) {
	if f.Client == nil {
		f.Client = http.DefaultClient
	}
	base := strings.TrimRight(f.BaseURL, "/")
	if base == "" {
		return nil, fmt.Errorf("apiserver base URL is empty")
	}

	var pathParts []string
	if res.Group == "" {
		pathParts = append(pathParts, "api", res.Version)
	} else {
		pathParts = append(pathParts, "apis", res.Group, res.Version)
	}
	if res.Namespaced && namespace != "" {
		pathParts = append(pathParts, "namespaces", url.PathEscape(namespace))
	}
	pathParts = append(pathParts, url.PathEscape(res.Name))

	targetURL := base + "/" + strings.Join(pathParts, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json;as=PartialObjectMetadataList;v=v1;g=meta.k8s.io,application/json")

	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		return nil, ErrListForbidden
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list %s returned status %d", res.QualifiedName(), resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	var list objectListResponse
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		if item.Metadata.Name != "" {
			names = append(names, item.Metadata.Name)
		}
	}
	return names, nil
}
