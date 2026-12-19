package cmuxctl

import (
	"fmt"
	"strconv"
	"strings"
)

// Release is a runtime version, never a CLI or mapping schema version.
type Release [3]uint64

func parseRelease(raw string) (Release, bool) {
	var v Release
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(raw), "v"), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, s := range parts {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return Release{}, false
		}
		v[i] = n
	}
	return v, true
}
func (v Release) less(w Release) bool {
	for i, n := range v {
		if n != w[i] {
			return n < w[i]
		}
	}
	return false
}

// A zero range is a method-compatible baseline. Nonzero ranges are inclusive.
type Contract[T any] struct {
	Min, Max Release
	Methods  []string
	Adapter  T
}

func Resolve[T any](caps Capabilities, entries ...Contract[T]) (T, error) {
	var zero, selected T
	version, known := parseRelease(caps.RuntimeVersion)
	best, count := 0, 0
	for _, entry := range entries {
		rank := 1
		if entry.Min != (Release{}) || entry.Max != (Release{}) {
			if !known || version.less(entry.Min) || entry.Max.less(version) {
				continue
			}
			rank = 2
			if entry.Min == entry.Max {
				rank = 3
			}
		}
		if rank < best || caps.Require(entry.Methods...) != nil {
			continue
		}
		if rank > best {
			best, count, selected = rank, 0, entry.Adapter
		}
		count++
	}
	if count == 0 {
		return zero, fmt.Errorf("no compatible cmux adapter")
	}
	if count > 1 {
		return zero, fmt.Errorf("ambiguous cmux adapters")
	}
	return selected, nil
}

func (c Capabilities) Require(methods ...string) error {
	for _, m := range methods {
		if !c.Supports(m) {
			return fmt.Errorf("cmux capability missing: %s", m)
		}
	}
	return nil
}
