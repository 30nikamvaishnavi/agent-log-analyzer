package report

import (
	"encoding/json"
	"io"
)

// WriteJSON serializes the Report as pretty-printed machine-readable JSON.
func WriteJSON(w io.Writer, rep *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
