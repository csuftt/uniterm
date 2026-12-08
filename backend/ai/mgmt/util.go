package mgmt

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// newID mirrors the frontend's id formats (<prefix>-<unix ms>-<random>) so
// records created by the AI look like UI-created ones.
func newID(prefix string) string {
	return fmt.Sprintf("%s-%d-%s", prefix, time.Now().UnixMilli(), strings.ToLower(rand.Text()[:8]))
}

func trim(s string) string { return strings.TrimSpace(s) }

// deref reads a parent/group reference, "" for none.
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// parentRef builds a parent/group reference, nil for the root / no group.
func parentRef(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

// sameRef reports whether two references point at the same group (nil = none).
func sameRef(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func idSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// structMap round-trips v through JSON into a generic map, so a struct's
// fields can be handled by name (redaction, option handling) without
// reflection.
func structMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// checkPort validates a user-supplied port.
func checkPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535 (got %d)", port)
	}
	return nil
}

// sortedKeys returns m's keys in a stable order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
