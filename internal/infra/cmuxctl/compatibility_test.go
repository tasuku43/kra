package cmuxctl

import "testing"

func TestResolveCompatibility(t *testing.T) {
	base := Contract[string]{Adapter: "base"}
	family := Contract[string]{Min: Release{0, 64, 0}, Max: Release{0, 64, 99}, Adapter: "family"}
	exact := Contract[string]{Min: Release{0, 64, 22}, Max: Release{0, 64, 22}, Methods: []string{"create"}, Adapter: "exact"}
	for _, tc := range []struct{ version, want string }{
		{"v0.64.22", "exact"}, {"0.64.0", "family"}, {"0.64.99", "family"}, {"0.65.0", "base"}, {"", "base"}, {"dev", "base"},
	} {
		caps := Capabilities{RuntimeVersion: tc.version, Methods: map[string]struct{}{"create": {}}}
		if got, err := Resolve(caps, base, family, exact); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	caps := Capabilities{RuntimeVersion: "0.64.22"}
	if _, err := Resolve(caps, family, family); err == nil {
		t.Fatal("overlapping ranges")
	}
	if _, err := Resolve(caps, exact); err == nil {
		t.Fatal("missing method")
	}
}
