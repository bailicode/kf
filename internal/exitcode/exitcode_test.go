package exitcode

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodeOf(t *testing.T) {
	t.Parallel()

	base := errors.New("boom")

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil returns OK", err: nil, want: OK},
		{name: "plain error returns General", err: base, want: General},
		{name: "wrapped Usage error", err: Wrap(Usage, base), want: Usage},
		{name: "wrapped Ambiguous error", err: fmt.Errorf("match failed: %w", Wrap(Ambiguous, base)), want: Ambiguous},
		{name: "wrapped Canceled error", err: Wrap(Canceled, base), want: Canceled},
		{name: "wrapped Unsupported error", err: Wrap(Unsupported, base), want: Unsupported},
		{name: "wrap nil returns nil", err: Wrap(Usage, nil), want: OK},
		{name: "zero coded error falls back to General", err: &CodedError{Code: 0, Err: base}, want: General},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := CodeOf(tc.err); got != tc.want {
				t.Fatalf("CodeOf(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}
