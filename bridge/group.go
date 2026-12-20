package bridge

import (
	"encoding/json"
	"fmt"
	"strings"

	"medivhc/tracekit/internal/agg"
)

// GroupDimensions is the documented set of `bridge stats --by` dimensions. It
// matches the NDJSON `tracekit stats --by` set (T-61) so the two summaries
// cannot drift apart.
const GroupDimensions = "level|event|span|trace|parent|kv:KEY|none"

// NormalizeGroupDimension validates a bridge grouping dimension and returns its
// canonical spelling. The empty string and "none" mean "no group rows".
func NormalizeGroupDimension(dim string) (string, error) {
	dim = strings.TrimSpace(dim)
	switch dim {
	case "", "none", "level", "event", "span", "trace", "parent":
		return dim, nil
	}
	if strings.HasPrefix(dim, "kv:") {
		key := strings.TrimSpace(strings.TrimPrefix(dim, "kv:"))
		if key == "" {
			return "", fmt.Errorf("unknown group dimension %q (want %s)", dim, GroupDimensions)
		}
		return "kv:" + key, nil
	}
	return "", fmt.Errorf("unknown group dimension %q (want %s)", dim, GroupDimensions)
}

// GroupCounts counts the stored events per group under dim. The dimension set
// and the rendered keys are shared with `tracekit stats --by` and
// `query --agg --group-by`: level/event/trace/span/parent are answered from the
// indexed columns (which already store the wire spellings), and kv:KEY decodes
// the stored compact kv object and renders values through agg.FormatValue.
//
// A dimension of "" or "none" returns a nil map, meaning "no group rows".
// Counts cover the whole database; callers apply --top.
func (s *Store) GroupCounts(dim string) (map[string]int64, error) {
	dim, err := NormalizeGroupDimension(dim)
	if err != nil {
		return nil, fmt.Errorf("bridge: %w", err)
	}
	switch dim {
	case "", "none":
		return nil, nil
	case "level":
		return s.countByColumn("level_name")
	case "event", "span", "trace", "parent":
		return s.countByColumn(dim)
	}
	return s.countByKV(strings.TrimPrefix(dim, "kv:"))
}

// countByColumn groups by a column whose stored spelling is already the wire
// rendering used by the query path (level name and 0x-prefixed ids).
func (s *Store) countByColumn(column string) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT ` + column + `, COUNT(*) FROM events GROUP BY ` + column)
	if err != nil {
		return nil, fmt.Errorf("bridge: group by %s: %w", column, err)
	}
	defer rows.Close()
	counts := make(map[string]int64)
	for rows.Next() {
		var key string
		var n int64
		if err := rows.Scan(&key, &n); err != nil {
			return nil, fmt.Errorf("bridge: scan group %s: %w", column, err)
		}
		counts[key] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bridge: group by %s: %w", column, err)
	}
	return counts, nil
}

// countByKV decodes the stored compact kv object per row. Numbers keep their
// literal token via json.Number, so group keys stay byte-identical to the
// NDJSON path (agg.FormatValue renders json.Number verbatim).
func (s *Store) countByKV(key string) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT kv FROM events`)
	if err != nil {
		return nil, fmt.Errorf("bridge: group by kv:%s: %w", key, err)
	}
	defer rows.Close()
	counts := make(map[string]int64)
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, fmt.Errorf("bridge: scan kv:%s: %w", key, err)
		}
		var kv map[string]any
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		if err := dec.Decode(&kv); err != nil {
			return nil, fmt.Errorf("bridge: decode kv:%s: %w", key, err)
		}
		group := agg.KVGroupKey(kv, key)
		counts[group]++
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bridge: group by kv:%s: %w", key, err)
	}
	return counts, nil
}
