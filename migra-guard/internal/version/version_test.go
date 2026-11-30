package version

import (
	"runtime"
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()
	vcsBuild := &debug.BuildInfo{
		Main: debug.Module{
			Path:    "github.com/migraguard/migra-guard",
			Version: "v0.1.1-0.20261130120000-abcdef123456+dirty",
		},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abcdef1234567890abcdef1234567890abcdef12"},
			{Key: "vcs.time", Value: "2026-11-30T12:00:00Z"},
			{Key: "vcs.modified", Value: "true"},
		},
	}

	tests := []struct {
		name                        string
		ldVersion, ldCommit, ldDate string
		build                       *debug.BuildInfo
		want                        Info
	}{
		{
			name:      "linker values take precedence over build info",
			ldVersion: "v1.2.3",
			ldCommit:  "1111111",
			ldDate:    "2026-01-02T03:04:05Z",
			build:     vcsBuild,
			want:      Info{Version: "v1.2.3", Commit: "1111111", Date: "2026-01-02T03:04:05Z", Modified: true},
		},
		{
			name:  "build info fills in missing values",
			build: vcsBuild,
			want: Info{
				Version:  vcsBuild.Main.Version,
				Commit:   "abcdef1234567890abcdef1234567890abcdef12",
				Date:     "2026-11-30T12:00:00Z",
				Modified: true,
			},
		},
		{
			name:  "devel module version is not reported as a version",
			build: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			want:  Info{Version: develVersion},
		},
		{
			name: "no build info",
			want: Info{Version: develVersion},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := resolve(tt.ldVersion, tt.ldCommit, tt.ldDate, tt.build)
			if got.GoVersion != runtime.Version() {
				t.Errorf("GoVersion = %q, want %q", got.GoVersion, runtime.Version())
			}
			if want := runtime.GOOS + "/" + runtime.GOARCH; got.Platform != want {
				t.Errorf("Platform = %q, want %q", got.Platform, want)
			}
			got.GoVersion, got.Platform = "", ""
			if got != tt.want {
				t.Errorf("resolve() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestGetReportsAVersion(t *testing.T) {
	t.Parallel()
	if v := Get().Version; v == "" {
		t.Fatal("Get().Version is empty")
	}
}
