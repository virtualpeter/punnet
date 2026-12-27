package check

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func lookupJSON(data []byte, path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("json path is empty")
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return "", err
	}
	cur := root
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			return "", fmt.Errorf("invalid json path %q", path)
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[part]
			if !ok {
				return "", fmt.Errorf("json path %q: missing key %q", path, part)
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil {
				return "", fmt.Errorf("json path %q: expected index, got %q", path, part)
			}
			if i < 0 || i >= len(node) {
				return "", fmt.Errorf("json path %q: index %d out of range", path, i)
			}
			cur = node[i]
		default:
			return "", fmt.Errorf("json path %q: cannot descend into %T", path, cur)
		}
	}
	return stringify(cur), nil
}

func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case json.Number:
		return t.String()
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}
