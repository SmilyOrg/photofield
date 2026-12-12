package search

import (
	"strings"
	"testing"
)

// GHSA-fh7h-xgmr-x68h: a negative k in the search expression used to parse
// without error (ExpressionInt accepts "-1"), and the value was later passed
// straight into make() with a negative capacity, panicking the process.
// The expression layer must now report an error for negative k.
func TestExpressionNegativeKIsRejected(t *testing.T) {
	for _, search := range []string{
		"k:-1",
		"filter:knn k:-1",
		"filter:knn k:-100 tag:cat",
	} {
		t.Run(search, func(t *testing.T) {
			q, err := Parse(search)
			if err != nil {
				t.Fatalf("Failed to parse %q: %v", search, err)
			}

			expr, err := q.Expression()
			if err == nil {
				t.Fatalf("Expected an error for %q but got none", search)
			}
			if !strings.Contains(err.Error(), "k must not be negative") {
				t.Errorf("Expected negative-k error for %q, got %v", search, err)
			}
			if expr.K.Error == nil {
				t.Errorf("Expected k field error for %q", search)
			}

			// The k field error must be aggregated into expr.Errors so
			// callers that inspect the expression see it too.
			found := false
			for _, meta := range expr.Errors {
				if meta.Name == "k" {
					found = true
				}
			}
			if !found {
				t.Errorf("Expected k in aggregated errors for %q, got %v", search, expr.Errors)
			}
		})
	}
}

// Positive k must keep working (and zero stays accepted, since it cannot
// crash anything — it simply yields no results).
func TestExpressionNonNegativeKStillParses(t *testing.T) {
	for _, tc := range []struct {
		search string
		want   int64
	}{
		{"k:5", 5},
		{"filter:knn k:1 tag:cat", 1},
		{"k:0", 0},
	} {
		t.Run(tc.search, func(t *testing.T) {
			q, err := Parse(tc.search)
			if err != nil {
				t.Fatalf("Failed to parse %q: %v", tc.search, err)
			}
			expr, err := q.Expression()
			if err != nil {
				t.Fatalf("Unexpected error for %q: %v", tc.search, err)
			}
			if !expr.K.Present || expr.K.Value != tc.want {
				t.Errorf("Expected k=%d for %q, got %+v", tc.want, tc.search, expr.K)
			}
		})
	}
}