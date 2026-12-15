package policy

import (
	"testing"

	"mrta/api-service/internal/models"
)

func TestMaskValue(t *testing.T) {
	tests := []struct {
		piiType string
		in      any
		want    string
	}{
		{"name", "สมชาย", "ส●●●●"},
		{"email", "somchai.j@mrta.co.th", "●●●●@mrta.co.th"},
		{"phone", "081-234-5678", "●●●●●●5678"},
		{"date", "1990-05-14", "1990"},
		{"other", "1100500123456", "●●●●"},
	}

	for _, tc := range tests {
		got := MaskValue(tc.in, tc.piiType)
		if got != tc.want {
			t.Fatalf("MaskValue(%q, %v) = %q; want %q", tc.piiType, tc.in, got, tc.want)
		}
	}
}

func TestMaskRows(t *testing.T) {
	cols := []models.Column{
		{Name: "EmployeeID", DataType: "varchar", PII: false},
		{Name: "EmployeeFirstNameTH", DataType: "varchar", PII: true},
		{Name: "EmployeeMobilePhone", DataType: "varchar", PII: true},
	}
	rows := [][]any{
		{"EMP001", "สมชาย", "0891112233"},
	}

	masked, maskedCols := MaskRows(cols, rows)
	if len(maskedCols) != 2 {
		t.Fatalf("expected 2 masked cols, got %v", maskedCols)
	}
	if masked[0][0] != "EMP001" {
		t.Fatalf("non-PII column mutated: %v", masked[0][0])
	}
	if masked[0][1] != "ส●●●●" {
		t.Fatalf("name not masked properly: %v", masked[0][1])
	}
	if masked[0][2] != "●●●●●●2233" {
		t.Fatalf("phone not masked properly: %v", masked[0][2])
	}
}
