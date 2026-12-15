package policy

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"mrta/api-service/internal/models"
)

const maskGlyph = "●●●●"

// InferPIIType infers the masking category from column metadata or column name.
func InferPIIType(col models.Column) string {
	if col.PIIType != "" {
		return strings.ToLower(col.PIIType)
	}
	name := strings.ToLower(col.Name)
	switch {
	case strings.Contains(name, "email"):
		return "email"
	case strings.Contains(name, "phone") || strings.Contains(name, "mobile") || strings.Contains(name, "tel"):
		return "phone"
	case strings.Contains(name, "birth") || strings.Contains(name, "dob"):
		return "date"
	case strings.Contains(name, "name") || strings.Contains(name, "username"):
		return "name"
	default:
		return "other"
	}
}

// MaskValue masks a single PII value according to the MRTA masking policy (§6).
func MaskValue(val any, piiType string) string {
	if val == nil {
		return maskGlyph
	}
	s := strings.TrimSpace(fmt.Sprint(val))
	if s == "" {
		return maskGlyph
	}

	switch strings.ToLower(piiType) {
	case "name":
		r, size := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && size <= 1 {
			return maskGlyph
		}
		return string(r) + maskGlyph

	case "email":
		parts := strings.SplitN(s, "@", 2)
		if len(parts) == 2 && parts[1] != "" {
			return maskGlyph + "@" + parts[1]
		}
		return maskGlyph

	case "phone":
		runes := []rune(s)
		if len(runes) <= 4 {
			return maskGlyph
		}
		return "●●●●●●" + string(runes[len(runes)-4:])

	case "date":
		// Keep year only (handles YYYY-MM-DD, DD/MM/YYYY, or 4-digit year).
		if len(s) >= 4 && isAllDigits(s[:4]) {
			return s[:4]
		}
		if parts := strings.Split(s, "/"); len(parts) == 3 && len(parts[2]) >= 4 {
			return parts[2][:4]
		}
		return maskGlyph

	default:
		return maskGlyph
	}
}

// MaskRows applies PII masking to a slice of tabular rows and returns the masked rows and list of masked column names.
func MaskRows(cols []models.Column, rows [][]any) ([][]any, []string) {
	piiIdx := make(map[int]string)
	var maskedCols []string
	for i, c := range cols {
		if c.PII {
			piiIdx[i] = InferPIIType(c)
			maskedCols = append(maskedCols, c.Name)
		}
	}
	if len(piiIdx) == 0 {
		return rows, []string{}
	}

	out := make([][]any, len(rows))
	for rIdx, row := range rows {
		cloned := make([]any, len(row))
		copy(cloned, row)
		for colIdx, pType := range piiIdx {
			if colIdx < len(cloned) {
				cloned[colIdx] = MaskValue(cloned[colIdx], pType)
			}
		}
		out[rIdx] = cloned
	}
	return out, maskedCols
}

func isAllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}
