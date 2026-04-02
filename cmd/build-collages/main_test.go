package main

import "testing"

func TestResolveRenderWorkers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		requested int
		want      int
	}{
		{name: "explicit worker count", requested: 7, want: 7},
		{name: "auto worker count stays positive", requested: 0, want: 4},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveRenderWorkers(tc.requested)
			if tc.requested > 0 {
				if got != tc.want {
					t.Fatalf("resolveRenderWorkers(%d) = %d, want %d", tc.requested, got, tc.want)
				}
				return
			}
			if got < 1 || got > tc.want {
				t.Fatalf("resolveRenderWorkers(%d) = %d, want 1..%d", tc.requested, got, tc.want)
			}
		})
	}
}
