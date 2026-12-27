package check

import (
	"fmt"

	"punnet/internal/plist"
)

func plistDict(data []byte) (map[string]plist.Value, error) {
	root, err := plist.Parse(data)
	if err != nil {
		return nil, err
	}
	switch root.Kind {
	case "dict":
		return root.Dict, nil
	case "array":
		if len(root.Array) == 0 {
			return nil, fmt.Errorf("plist array is empty")
		}
		if root.Array[0].Kind != "dict" {
			return nil, fmt.Errorf("plist array[0] is %s, want dict", root.Array[0].Kind)
		}
		return root.Array[0].Dict, nil
	default:
		return nil, fmt.Errorf("plist root is %s, want dict or array", root.Kind)
	}
}
