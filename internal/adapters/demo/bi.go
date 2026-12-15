package demo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// BIAdapter provides demo Superset dashboards and server-side RLS guest tokens.
type BIAdapter struct {
	supersetDomain string
	dashboards     []models.Dashboard
}

func NewBIAdapter(supersetDomain string) *BIAdapter {
	if supersetDomain == "" {
		supersetDomain = "http://localhost:8088"
	}
	updated := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	return &BIAdapter{
		supersetDomain: supersetDomain,
		dashboards: []models.Dashboard{
			{
				ID:             "dash.ridership_overview",
				Title:          "ภาพรวมผู้โดยสาร 4 สาย (น้ำเงิน ม่วง เหลือง ชมพู)",
				Description:    "จำนวนผู้โดยสารรายวัน/รายเดือน และ Top 10 สถานีแยกตามสายรถไฟฟ้า",
				Classification: constants.ClassPublic,
				Owner:          &models.Owner{Department: "ฝปก.", Name: "ฝ่ายปฏิบัติการ"},
				DatasetIDs:     []string{"ridership.blue_line_daily", "ridership.purple_line_daily", "ridership.yellow_line_daily", "ridership.pink_line_daily"},
				UpdatedAt:      updated,
				SupersetUUID:   "5e1f0c2a-9d4b-4e8a-a1c3-7f2b6d9e0a14",
			},
			{
				ID:             "dash.operations_kpi",
				Title:          "KPI การเดินรถ ความตรงต่อเวลา และความเร็วเฉลี่ย",
				Description:    "ติดตามความตรงต่อเวลา เที่ยวเดินรถ และความเร็วเฉลี่ยทั้ง 4 สายเทียบเกณฑ์ ≥ 99.50%",
				Classification: constants.ClassPublic,
				Owner:          &models.Owner{Department: "ฝปก.", Name: "ฝ่ายปฏิบัติการ"},
				DatasetIDs:     []string{"operations.blue_line_punctuality", "operations.purple_line_punctuality", "operations.yellow_line_punctuality", "operations.pink_line_punctuality"},
				UpdatedAt:      updated,
				SupersetUUID:   "6f2a1d3b-8e5c-4f9b-b2d4-8a3c7e0f1b25",
			},
			{
				ID:             "dash.revenue_overview",
				Title:          "รายได้ค่าโดยสารและรายได้ต่อผู้โดยสาร (สายสีน้ำเงิน-ม่วง)",
				Description:    "สรุปรายได้ค่าโดยสารรายเดือน เปรียบเทียบแนวโน้มและรายได้เฉลี่ยต่อเที่ยว",
				Classification: constants.ClassInternal,
				Owner:          &models.Owner{Department: "ฝธด.", Name: "ฝ่ายธุรกิจและเดินรถ"},
				DatasetIDs:     []string{"revenue.blue_line_monthly", "revenue.purple_line_monthly"},
				UpdatedAt:      updated,
				SupersetUUID:   "7a3b2e4c-7d6a-4a0c-c3e5-9b4d8f1a2c36",
			},
			{
				ID:             "dash.service_complaints",
				Title:          "สรุปการสอบถามและเรื่องร้องเรียนผู้โดยสาร (1543)",
				Description:    "วิเคราะห์ประเด็นร้องเรียน ช่องทางรับเรื่อง และแนวโน้มรายปีงบประมาณ",
				Classification: constants.ClassInternal,
				Owner:          &models.Owner{Department: "สสอ.", Name: "สำนักสื่อสารองค์กร"},
				DatasetIDs:     []string{"service.inquiries_complaints"},
				UpdatedAt:      updated,
				SupersetUUID:   "8b4c3f5d-6c7b-4b1d-d4f6-0c5e9a2b3d47",
			},
			{
				ID:             "dash.hr_workforce",
				Title:          "โครงสร้างกำลังคนแยกตามสังกัด (Confidential · ปกปิด PII)",
				Description:    "ภาพรวมจำนวนบุคลากรแยกตามฝ่ายและตำแหน่งงาน (ต้องได้รับอนุมัติสิทธิ์หรือเป็นเจ้าของข้อมูล)",
				Classification: constants.ClassConfidential,
				Owner:          &models.Owner{Department: "ฝทบ.", Name: "ฝ่ายบริหารทรัพยากรบุคคล"},
				DatasetIDs:     []string{"hr.employees"},
				UpdatedAt:      updated,
				SupersetUUID:   "9c5d4a6e-5b8c-4c2e-e5a7-1d6f0b3c4e58",
			},
		},
	}
}

func (b *BIAdapter) Health(ctx context.Context) string { return "ok" }

func (b *BIAdapter) List(ctx context.Context, q string) ([]models.Dashboard, error) {
	qLower := strings.ToLower(strings.TrimSpace(q))
	var out []models.Dashboard
	for _, d := range b.dashboards {
		if qLower != "" {
			hay := strings.ToLower(d.ID + " " + d.Title + " " + d.Description)
			if !strings.Contains(hay, qLower) {
				continue
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func (b *BIAdapter) Get(ctx context.Context, id string) (*models.Dashboard, error) {
	for _, d := range b.dashboards {
		if d.ID == id {
			cp := d
			return &cp, nil
		}
	}
	return nil, nil
}

func (b *BIAdapter) GuestToken(ctx context.Context, dash *models.Dashboard, principal models.Principal, rls []adapters.RLSClause, ttl time.Duration) (*models.GuestToken, error) {
	now := time.Now().UTC()
	exp := now.Add(ttl)

	header, _ := json.Marshal(map[string]any{"alg": "HS256", "typ": "JWT"})
	payload, _ := json.Marshal(map[string]any{
		"user":      map[string]any{"username": principal.Username, "department": principal.Department},
		"resources": []map[string]any{{"type": "dashboard", "id": dash.SupersetUUID}},
		"rls_rules": rls,
		"iat":       now.Unix(),
		"exp":       exp.Unix(),
		"type":      "guest",
	})
	tok := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + ".demo_sig"

	return &models.GuestToken{
		Token:                 tok,
		ExpiresAt:             exp,
		SupersetDashboardUUID: dash.SupersetUUID,
		SupersetDomain:        b.supersetDomain,
	}, nil
}
