package check

import (
	"fmt"
	"regexp"
)

func applyRegex(value, pattern, what string) (string, error) {
	if pattern == "" {
		return value, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", err
	}
	m := re.FindStringSubmatch(value)
	if m == nil {
		return "", fmt.Errorf("%s %q did not match %s", what, value, pattern)
	}
	if len(m) > 1 {
		return m[1], nil
	}
	return m[0], nil
}
