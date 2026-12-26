package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bailicode/kf/internal/syntax"
)

func TestFetcherAggregatedV2AndETag304(t *testing.T) {
	t.Parallel()

	var coreHits, apisHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "v=v2") {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		switch r.URL.Path {
		case "/api":
			coreHits.Add(1)
			if r.Header.Get("If-None-Match") == `"core-v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"core-v1"`)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"kind":       "APIGroupDiscoveryList",
				"apiVersion": "apidiscovery.k8s.io/v2",
				"items": []any{
					map[string]any{
						"metadata": map[string]any{"name": ""},
						"versions": []any{
							map[string]any{
								"version": "v1",
								"resources": []any{
									map[string]any{
										"resource":         "pods",
										"singularResource": "pod",
										"scope":            "Namespaced",
										"shortNames":       []string{"po"},
										"verbs":            []string{"get", "list", "delete"},
										"responseKind":     map[string]any{"kind": "Pod"},
									},
									map[string]any{
										"resource": "pods/log",
										"scope":    "Namespaced",
									},
								},
							},
						},
					},
				},
			})
		case "/apis":
			apisHits.Add(1)
			if r.Header.Get("If-None-Match") == `"apis-v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"apis-v1"`)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"kind":       "APIGroupDiscoveryList",
				"apiVersion": "apidiscovery.k8s.io/v2",
				"items": []any{
					map[string]any{
						"metadata": map[string]any{"name": "example.io"},
						"versions": []any{
							map[string]any{
								"version": "v1",
								"resources": []any{
									map[string]any{
										"resource":     "widgets",
										"scope":        "Namespaced",
										"shortNames":   []string{"wg"},
										"verbs":        []string{"get", "list"},
										"responseKind": map[string]any{"kind": "Widget"},
									},
								},
							},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	f := &Fetcher{BaseURL: srv.URL, Client: srv.Client()}
	res1, err := f.Fetch(context.Background(), "ck", nil)
	if err != nil {
		t.Fatalf("first Fetch error: %v", err)
	}
	if res1.Snapshot.Protocol != ProtocolAggregatedV2 || len(res1.Snapshot.Resources) != 2 {
		t.Fatalf("unexpected v2 snapshot: %+v", res1.Snapshot)
	}

	// Second fetch with ETags returns 304 NotModified and preserves resources.
	res2, err := f.Fetch(context.Background(), "ck", &res1.Snapshot)
	if err != nil {
		t.Fatalf("second Fetch error: %v", err)
	}
	if !res2.NotModified || len(res2.Snapshot.Resources) != 2 {
		t.Fatalf("expected 304 NotModified preserving 2 resources, got: %+v", res2)
	}
}

func TestFetcherFallbackToLegacyAndBrokenAPIService(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept"), "APIGroupDiscoveryList") {
			// Legacy cluster ignores Accept and returns APIVersions/APIGroupList.
			if r.URL.Path == "/api" {
				_ = json.NewEncoder(w).Encode(map[string]any{"kind": "APIVersions", "versions": []string{"v1"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": "APIGroupList"})
			return
		}
		switch r.URL.Path {
		case "/api":
			_ = json.NewEncoder(w).Encode(map[string]any{"versions": []string{"v1"}})
		case "/api/v1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resources": []any{
					map[string]any{"name": "nodes", "namespaced": false, "kind": "Node", "shortNames": []string{"no"}, "verbs": []string{"get", "list"}},
				},
			})
		case "/apis":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"groups": []any{
					map[string]any{"name": "broken.io", "preferredVersion": map[string]any{"groupVersion": "broken.io/v1", "version": "v1"}},
					map[string]any{"name": "acme.io", "preferredVersion": map[string]any{"groupVersion": "acme.io/v1", "version": "v1"}},
				},
			})
		case "/apis/broken.io/v1":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/apis/acme.io/v1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resources": []any{
					map[string]any{"name": "widgets", "namespaced": true, "kind": "Widget", "shortNames": []string{"wg"}, "verbs": []string{"get", "list"}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	f := &Fetcher{BaseURL: srv.URL, Client: srv.Client()}
	res, err := f.Fetch(context.Background(), "legacy", nil)
	if err != nil {
		t.Fatalf("legacy Fetch error: %v", err)
	}
	if res.Snapshot.Protocol != ProtocolLegacy || len(res.Snapshot.Resources) != 2 {
		t.Fatalf("unexpected legacy snapshot: %+v", res.Snapshot)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected warning for broken APIService")
	}
}

func TestResolveResourceConflictDeterministic(t *testing.T) {
	t.Parallel()

	resources := []syntax.ResourceInfo{
		{Group: "z.io", Name: "widgets", ShortNames: []string{"wg"}, Namespaced: true},
		{Group: "a.io", Name: "widgets", ShortNames: []string{"wg"}, Namespaced: true},
		{Group: "", Name: "pods", ShortNames: []string{"po"}, Namespaced: true},
	}

	res := ResolveResource("wg", resources)
	if !res.Found || res.Info.QualifiedName() != "widgets.a.io" || !strings.Contains(res.Warning, "widgets.z.io") {
		t.Fatalf("unexpected conflict resolution: %+v", res)
	}

	explicit := ResolveResource("widgets.z.io", resources)
	if !explicit.Found || explicit.Info.QualifiedName() != "widgets.z.io" || explicit.Warning != "" {
		t.Fatalf("explicit qualified match failed: %+v", explicit)
	}
}

func TestStoreSaveLoadAndFallback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// Make a file at base path so MkdirAll fails and Store falls back to TempDir.
	blocker := filepath.Join(dir, "blocker-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewStore(blocker)
	snap := CacheSnapshot{
		ClusterKey: "test-ck",
		Protocol:   ProtocolAggregatedV2,
		FetchedAt:  time.Now().UTC(),
		Resources:  []syntax.ResourceInfo{{Name: "pods", Namespaced: true}},
	}
	if err := s.SaveDiscovery(snap); err != nil {
		t.Fatalf("SaveDiscovery with fallback failed: %v", err)
	}
	loaded, fresh := s.LoadDiscovery("test-ck", time.Minute)
	if !fresh || loaded == nil || len(loaded.Resources) != 1 {
		t.Fatalf("LoadDiscovery failed: loaded=%+v fresh=%v", loaded, fresh)
	}
	_ = s.Clear()
}

func TestListObjectsAndRBAC403(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/pay/pods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{"metadata": map[string]any{"name": "api-1"}},
					map[string]any{"metadata": map[string]any{"name": "api-2"}},
				},
			})
		case "/api/v1/namespaces/secret/pods":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	f := &Fetcher{BaseURL: srv.URL, Client: srv.Client()}
	po := syntax.ResourceInfo{Group: "", Version: "v1", Name: "pods", Namespaced: true}

	names, err := f.ListObjects(context.Background(), po, "pay")
	if err != nil {
		t.Fatalf("ListObjects error: %v", err)
	}
	if !reflect.DeepEqual(names, []string{"api-1", "api-2"}) {
		t.Fatalf("ListObjects names = %v, want [api-1 api-2]", names)
	}

	_, err = f.ListObjects(context.Background(), po, "secret")
	if !errors.Is(err, ErrListForbidden) {
		t.Fatalf("expected ErrListForbidden, got %v", err)
	}
}
