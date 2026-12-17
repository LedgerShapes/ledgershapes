package manifest

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"
)

func TestEntryIDs(t *testing.T) {
	tests := []struct {
		name    string
		fsys    fstest.MapFS
		want    []string
		wantErr error
	}{
		{
			name: "empty corpus",
			fsys: fstest.MapFS{"entries/.gitkeep": {}},
			want: []string{},
		},
		{
			name: "entries sorted, files and hidden directories skipped",
			fsys: fstest.MapFS{
				"entries/.gitkeep":                        {},
				"entries/.hidden/entry.json":              {},
				"entries/README.md":                       {},
				"entries/addr-muxed-tx-source/entry.json": {},
				"entries/addr-muxed-id-max/entry.json":    {},
			},
			want: []string{"addr-muxed-id-max", "addr-muxed-tx-source"},
		},
		{
			name:    "no entries directory",
			fsys:    fstest.MapFS{"VERSION": {}},
			wantErr: ErrNotCorpus,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EntryIDs(tt.fsys)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && !slices.Equal(got, tt.want) {
				t.Errorf("ids = %q, want %q", got, tt.want)
			}
		})
	}
}
