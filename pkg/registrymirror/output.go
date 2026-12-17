package registrymirror

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	FormatNDJSON    = "ndjson"
	FormatJSONArray = "json-array"
)

func WriteSpecs(w io.Writer, specs []PackageSpec, format string) error {
	switch format {
	case FormatJSONArray:
		if len(specs) == 0 {
			return nil
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(specs)

	case FormatNDJSON, "":
		for _, spec := range specs {
			data, err := json.Marshal(spec)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(w, string(data)); err != nil {
				return err
			}
		}
		return nil

	default:
		return fmt.Errorf("unknown format: %s (use '%s' or '%s')", format, FormatNDJSON, FormatJSONArray)
	}
}

func SplitList(s string) []string {
	if s == "" {
		return nil
	}
	items := strings.Split(s, ",")
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items
}
