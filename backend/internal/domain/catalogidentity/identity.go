// Package catalogidentity holds the established cross-Source catalog keys.
package catalogidentity

import (
	"strconv"
	"strings"
)

// SetCode retains the aliases used by the Collector's manual ingester.
func SetCode(code string) string {
	switch code {
	case "MP":
		return "M-P"
	case "SVP":
		return "SV-P"
	case "SMP":
		return "SM-P"
	case "SP":
		return "S-P"
	case "AS4Di":
		return "AS4D"
	case "AS3Di":
		return "AS3D"
	case "AS2Di":
		return "AS2D"
	default:
		return code
	}
}

// NumericCardID compares whole numeric IDs, never digits cut from special IDs.
func NumericCardID(id string) (int, bool) {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(id)
	return n, err == nil
}

// CardNumberKey compares numeric formatting without changing source-native text numbers.
func CardNumberKey(number string) string {
	head, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(number), "No. "), "/")
	if n, ok := NumericCardID(strings.TrimSpace(head)); ok {
		return strconv.Itoa(n)
	}
	return number
}
