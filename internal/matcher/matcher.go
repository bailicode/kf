// Package matcher implements safe, non-regex four-tier fuzzy matching for Kubernetes object names.
package matcher

import (
	"sort"
	"strings"
)

// Tier represents the match precision level from highest to lowest.
type Tier int

const (
	TierNone Tier = iota
	TierExact
	TierPrefix
	TierSubstring
	TierSubsequence
)

// Status describes the match outcome cardinality.
type Status int

const (
	StatusNotFound Status = iota
	StatusUnique
	StatusAmbiguous
)

// Result contains the match decision and deterministically sorted candidates.
type Result struct {
	Status     Status
	Tier       Tier
	Match      string
	Candidates []string
}

// Match resolves query against candidates using literal non-regex matching:
// Exact > Prefix > Substring > Subsequence.
// When exactOnly is true, only exact matches are accepted.
func Match(query string, candidates []string, exactOnly bool) Result {
	if query == "" {
		return Result{Status: StatusNotFound}
	}

	// Deduplicate candidates while keeping original casing.
	seen := make(map[string]struct{}, len(candidates))
	unique := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		unique = append(unique, c)
	}

	var exact, prefix, substr, subseq []string
	qLower := strings.ToLower(query)

	for _, c := range unique {
		if c == query {
			exact = append(exact, c)
			continue
		}
		if exactOnly {
			continue
		}
		cLower := strings.ToLower(c)
		switch {
		case strings.HasPrefix(cLower, qLower):
			prefix = append(prefix, c)
		case strings.Contains(cLower, qLower):
			substr = append(substr, c)
		case isSubsequence(qLower, cLower):
			subseq = append(subseq, c)
		}
	}

	for _, group := range []struct {
		tier  Tier
		items []string
	}{
		{TierExact, exact},
		{TierPrefix, prefix},
		{TierSubstring, substr},
		{TierSubsequence, subseq},
	} {
		if len(group.items) == 0 {
			continue
		}
		sort.Strings(group.items)
		if len(group.items) == 1 {
			return Result{
				Status:     StatusUnique,
				Tier:       group.tier,
				Match:      group.items[0],
				Candidates: group.items,
			}
		}
		return Result{
			Status:     StatusAmbiguous,
			Tier:       group.tier,
			Candidates: group.items,
		}
	}

	return Result{Status: StatusNotFound}
}

func isSubsequence(needle, haystack string) bool {
	if needle == "" {
		return true
	}
	nr := []rune(needle)
	ni := 0
	for _, hr := range haystack {
		if hr == nr[ni] {
			ni++
			if ni == len(nr) {
				return true
			}
		}
	}
	return false
}
