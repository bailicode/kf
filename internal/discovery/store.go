package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store manages atomic on-disk XDG cache with graceful fallback to TempDir and memory.
type Store struct {
	BaseDir string

	mu          sync.RWMutex
	memDisc     map[string]CacheSnapshot
	memObjects  map[string]ObjectCache
	activeDir   string
	dirResolved bool
}

// NewStore creates a Store rooted at baseDir.
func NewStore(baseDir string) *Store {
	return &Store{
		BaseDir:    baseDir,
		memDisc:    make(map[string]CacheSnapshot),
		memObjects: make(map[string]ObjectCache),
	}
}

// ClusterKey computes a stable, path-safe cache key for (apiserver, context).
func ClusterKey(apiServer, contextName string) string {
	sum := sha256.Sum256([]byte(apiServer + "|" + contextName))
	return hex.EncodeToString(sum[:])[:16]
}

// ObjectCacheKey computes a stable key for (clusterKey, namespace, resource).
func ObjectCacheKey(clusterKey, namespace, resource string) string {
	sum := sha256.Sum256([]byte(clusterKey + "|" + namespace + "|" + resource))
	return hex.EncodeToString(sum[:])[:16]
}

// ActiveDir returns the effective writable cache directory (or "" if memory-only).
func (s *Store) ActiveDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirResolved {
		return s.activeDir
	}
	s.dirResolved = true

	candidates := []string{
		s.BaseDir,
		filepath.Join(os.TempDir(), "kf-cache"),
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if ensureWritableDir(dir) == nil {
			s.activeDir = dir
			return dir
		}
	}
	s.activeDir = ""
	return ""
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".kf-probe-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

// LoadDiscovery reads a cached discovery snapshot and reports whether it is fresh under ttl.
func (s *Store) LoadDiscovery(clusterKey string, ttl time.Duration) (*CacheSnapshot, bool) {
	s.mu.RLock()
	if snap, ok := s.memDisc[clusterKey]; ok {
		s.mu.RUnlock()
		return &snap, isFresh(snap.FetchedAt, ttl)
	}
	s.mu.RUnlock()

	dir := s.ActiveDir()
	if dir == "" {
		return nil, false
	}
	p := filepath.Join(dir, "discovery", clusterKey+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var snap CacheSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, false
	}
	s.mu.Lock()
	s.memDisc[clusterKey] = snap
	s.mu.Unlock()
	return &snap, isFresh(snap.FetchedAt, ttl)
}

// SaveDiscovery persists snap atomically (degrading silently to memory if disk is read-only).
func (s *Store) SaveDiscovery(snap CacheSnapshot) error {
	s.mu.Lock()
	s.memDisc[snap.ClusterKey] = snap
	s.mu.Unlock()

	dir := s.ActiveDir()
	if dir == "" {
		return nil
	}
	target := filepath.Join(dir, "discovery", snap.ClusterKey+".json")
	return writeAtomicJSON(target, snap)
}

// LoadObjects reads cached object names for one resource and reports whether they are fresh.
func (s *Store) LoadObjects(key string, ttl time.Duration) (*ObjectCache, bool) {
	s.mu.RLock()
	if oc, ok := s.memObjects[key]; ok {
		s.mu.RUnlock()
		return &oc, isFresh(oc.FetchedAt, ttl)
	}
	s.mu.RUnlock()

	dir := s.ActiveDir()
	if dir == "" {
		return nil, false
	}
	p := filepath.Join(dir, "objects", key+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var oc ObjectCache
	if err := json.Unmarshal(data, &oc); err != nil {
		return nil, false
	}
	s.mu.Lock()
	s.memObjects[key] = oc
	s.mu.Unlock()
	return &oc, isFresh(oc.FetchedAt, ttl)
}

// SaveObjects persists object names atomically.
func (s *Store) SaveObjects(key string, names []string) error {
	oc := ObjectCache{
		FetchedAt: time.Now().UTC(),
		Names:     append([]string(nil), names...),
	}
	s.mu.Lock()
	s.memObjects[key] = oc
	s.mu.Unlock()

	dir := s.ActiveDir()
	if dir == "" {
		return nil
	}
	target := filepath.Join(dir, "objects", key+".json")
	return writeAtomicJSON(target, oc)
}

// Clear removes all cached discovery and object files.
func (s *Store) Clear() error {
	s.mu.Lock()
	s.memDisc = make(map[string]CacheSnapshot)
	s.memObjects = make(map[string]ObjectCache)
	s.mu.Unlock()

	dir := s.ActiveDir()
	if dir == "" {
		return nil
	}
	var errs []error
	for _, sub := range []string{"discovery", "objects"} {
		p := filepath.Join(dir, sub)
		if err := os.RemoveAll(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func isFresh(fetchedAt time.Time, ttl time.Duration) bool {
	if fetchedAt.IsZero() || ttl <= 0 {
		return false
	}
	return time.Since(fetchedAt) < ttl
}

func writeAtomicJSON(target string, value any) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create cache dir %s: %w", parent, err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, ".kf-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		// Windows does not always overwrite via Rename if target exists.
		_ = os.Remove(target)
		if retryErr := os.Rename(tmpName, target); retryErr != nil {
			_ = os.Remove(tmpName)
			return retryErr
		}
	}
	return nil
}
