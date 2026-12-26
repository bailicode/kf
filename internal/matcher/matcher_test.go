package matcher

import (
	"reflect"
	"testing"
)

func TestMatchTiersAndSafety(t *testing.T) {
	t.Parallel()

	pods := []string{
		"api",
		"api-v1-aaa",
		"api-v1-bbb",
		"order-api-7f9b",
		"worker-billing-0",
		"regex[0].pod",
		"regexx0ypod",
	}

	tests := []struct {
		name      string
		query     string
		exactOnly bool
		wantStat  Status
		wantTier  Tier
		wantMatch string
		wantCands []string
	}{
		{
			name:      "exact wins over prefix and substring",
			query:     "api",
			wantStat:  StatusUnique,
			wantTier:  TierExact,
			wantMatch: "api",
		},
		{
			name:      "prefix ambiguous returns sorted candidates",
			query:     "api-v1",
			wantStat:  StatusAmbiguous,
			wantTier:  TierPrefix,
			wantCands: []string{"api-v1-aaa", "api-v1-bbb"},
		},
		{
			name:      "substring unique match",
			query:     "7f9b",
			wantStat:  StatusUnique,
			wantTier:  TierSubstring,
			wantMatch: "order-api-7f9b",
		},
		{
			name:      "subsequence unique match",
			query:     "wbl0",
			wantStat:  StatusUnique,
			wantTier:  TierSubsequence,
			wantMatch: "worker-billing-0",
		},
		{
			name:      "regex metacharacters treated literally",
			query:     "regex[0].pod",
			wantStat:  StatusUnique,
			wantTier:  TierExact,
			wantMatch: "regex[0].pod",
		},
		{
			name:      "partial regex metacharacters do not match wildcard",
			query:     "[0].p",
			wantStat:  StatusUnique,
			wantTier:  TierSubstring,
			wantMatch: "regex[0].pod",
		},
		{
			name:      "exactOnly rejects prefix",
			query:     "api-v1",
			exactOnly: true,
			wantStat:  StatusNotFound,
		},
		{
			name:     "not found",
			query:    "nonexistent",
			wantStat: StatusNotFound,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Match(tc.query, pods, tc.exactOnly)
			if got.Status != tc.wantStat {
				t.Fatalf("Match(%q) status = %v, want %v (got=%+v)", tc.query, got.Status, tc.wantStat, got)
			}
			if tc.wantTier != TierNone && got.Tier != tc.wantTier {
				t.Fatalf("Match(%q) tier = %v, want %v", tc.query, got.Tier, tc.wantTier)
			}
			if tc.wantMatch != "" && got.Match != tc.wantMatch {
				t.Fatalf("Match(%q) match = %q, want %q", tc.query, got.Match, tc.wantMatch)
			}
			if tc.wantCands != nil && !reflect.DeepEqual(got.Candidates, tc.wantCands) {
				t.Fatalf("Match(%q) candidates = %v, want %v", tc.query, got.Candidates, tc.wantCands)
			}
		})
	}
}
