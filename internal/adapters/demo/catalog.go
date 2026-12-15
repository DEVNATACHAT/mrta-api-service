package demo

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

type catalogJSONItem struct {
	ID             string   `json:"id"`
	DatasetNo      int      `json:"dataset_no"`
	Classification string   `json:"classification"`
	Refresh        string   `json:"refresh"`
	TitleTH        string   `json:"title_th"`
	Owner          string   `json:"owner"`
	PIIColumns     []string `json:"pii_columns"`
	File           string   `json:"file"`
	RowCount       int64    `json:"row_count"`
	Source         string   `json:"source"`
}

// CatalogAdapter implements both adapters.Catalog and adapters.Query from demo-data/.
type CatalogAdapter struct {
	baseDir  string
	records  map[string]*adapters.CatalogRecord
	ordered  []*adapters.CatalogRecord
}

func NewCatalogAdapter(demoDataDir, dataDictCSV string) (*CatalogAdapter, error) {
	ca := &CatalogAdapter{
		baseDir: demoDataDir,
		records: make(map[string]*adapters.CatalogRecord),
	}
	dictCols := loadDataDictionary(dataDictCSV)

	catPath := filepath.Join(demoDataDir, "catalog.json")
	raw, err := os.ReadFile(catPath)
	if err != nil {
		return nil, fmt.Errorf("read demo catalog.json: %w", err)
	}
	var items []catalogJSONItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("parse demo catalog.json: %w", err)
	}

	refreshed := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	nextRefresh := refreshed.Add(24 * time.Hour)

	for _, it := range items {
		category := strings.SplitN(it.ID, ".", 2)[0]
		csvPath := resolveCSVPath(demoDataDir, it.File)
		piiSet := make(map[string]bool, len(it.PIIColumns))
		for _, p := range it.PIIColumns {
			piiSet[p] = true
		}

		cols := buildColumns(it.DatasetNo, csvPath, dictCols, piiSet)
		rc := it.RowCount
		qScore := deterministicQuality(it.DatasetNo, refreshed)
		ownerName := departmentFullName(it.Owner)

		detail := models.DatasetDetail{
			ID:             it.ID,
			Title:          it.TitleTH,
			Description:    fmt.Sprintf("%s (ชุดข้อมูล #%d จากส่วนงาน %s · ข้อมูลจำลองสำหรับทดสอบระบบ)", it.TitleTH, it.DatasetNo, it.Owner),
			Category:       category,
			Classification: it.Classification,
			Owner: models.Owner{
				Department: it.Owner,
				Name:       ownerName,
			},
			Tags:         buildTags(category, it.TitleTH, it.Refresh),
			SourceFormat: sourceFormatFor(it.DatasetNo),
			TableFQN:     fmt.Sprintf("trino.gold.%s", strings.ReplaceAll(it.ID, ".", "_")),
			Version:      "1.0",
			RowCount:     &rc,
			Columns:      cols,
			QualityScore: qScore,
			Refresh: &models.RefreshInfo{
				Schedule:        scheduleFor(it.Refresh),
				LastRefreshedAt: &refreshed,
				NextRefreshAt:   &nextRefresh,
				Status:          "success",
			},
			LastRefreshedAt: &refreshed,
			UpdatedAt:       refreshed,
		}

		rec := &adapters.CatalogRecord{
			Detail:   detail,
			CSVPath:  csvPath,
			Source:   it.Source,
			OwnerOrg: it.Owner,
		}
		ca.records[it.ID] = rec
		ca.ordered = append(ca.ordered, rec)
	}

	// Add synthetic secret dataset for testing C1 & C5 (secret metadata hidden from non-admin/non-owner, never enters RAG).
	secretRows := int64(12)
	secretRec := &adapters.CatalogRecord{
		Detail: models.DatasetDetail{
			ID:             "budget.draft_2570",
			Title:          "ร่างแผนงบประมาณลงทุน ปีงบประมาณ 2570 (ชั้นความลับ Secret)",
			Description:    "เอกสารและข้อมูลร่างงบประมาณลงทุนประจำปี 2570 สำหรับทดสอบกฎความปลอดภัยชั้น Secret (C5: ห้ามเข้า RAG เด็ดขาด)",
			Category:       "plan",
			Classification: constants.ClassSecret,
			Owner:          models.Owner{Department: "ฝทบ.", Name: departmentFullName("ฝทบ.")},
			Tags:           []string{"งบประมาณ", "secret", "ร่าง"},
			SourceFormat:   "Excel",
			TableFQN:       "trino.restricted.budget_draft_2570",
			Version:        "0.9",
			RowCount:       &secretRows,
			Columns: []models.Column{
				{Name: "BudgetCode", DataType: "varchar(30)", Description: "รหัสโครงการงบประมาณ", Nullable: false, IsPrimaryKey: true},
				{Name: "ProjectName", DataType: "varchar(255)", Description: "ชื่อโครงการ", Nullable: false},
				{Name: "DraftAmountMillionTHB", DataType: "decimal(14,2)", Description: "วงเงินร่าง (ล้านบาท)", Nullable: false},
			},
			QualityScore:    deterministicQuality(99, refreshed),
			Refresh:         &models.RefreshInfo{Schedule: "on_change", LastRefreshedAt: &refreshed, Status: "success"},
			LastRefreshedAt: &refreshed,
			UpdatedAt:       refreshed,
		},
		Source:   "synthetic",
		OwnerOrg: "ฝทบ.",
	}
	ca.records[secretRec.Detail.ID] = secretRec
	ca.ordered = append(ca.ordered, secretRec)

	sort.Slice(ca.ordered, func(i, j int) bool { return ca.ordered[i].Detail.ID < ca.ordered[j].Detail.ID })
	return ca, nil
}

func (ca *CatalogAdapter) Health(ctx context.Context) string { return "ok" }

func (ca *CatalogAdapter) Search(ctx context.Context, q adapters.CatalogSearchQuery) ([]adapters.CatalogRecord, error) {
	qLower := strings.ToLower(strings.TrimSpace(q.Q))
	var out []adapters.CatalogRecord
	for _, rec := range ca.ordered {
		d := rec.Detail
		if q.Category != "" && !strings.EqualFold(d.Category, q.Category) {
			continue
		}
		if q.Classification != "" && !strings.EqualFold(d.Classification, q.Classification) {
			continue
		}
		if q.Owner != "" && d.Owner.Department != q.Owner && !strings.Contains(d.Owner.Name, q.Owner) {
			continue
		}
		if qLower != "" && !matchesQuery(d, qLower) {
			continue
		}
		out = append(out, *rec)
	}
	return out, nil
}

func (ca *CatalogAdapter) Get(ctx context.Context, id string) (*adapters.CatalogRecord, error) {
	rec, ok := ca.records[id]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (ca *CatalogAdapter) Lineage(ctx context.Context, id string, depth int) (*models.Lineage, error) {
	rec, ok := ca.records[id]
	if !ok {
		return nil, nil
	}
	srcID := "raw." + strings.ReplaceAll(id, ".", "_")
	silverID := "silver." + strings.ReplaceAll(id, ".", "_")
	dashID := "dash.ridership_overview"
	dashTitle := "Dashboard ภาพรวมผู้โดยสาร 4 สาย"
	if strings.HasPrefix(id, "revenue.") || strings.HasPrefix(id, "fare.") {
		dashID = "dash.revenue_overview"
		dashTitle = "Dashboard รายได้และอัตราค่าโดยสาร"
	} else if strings.HasPrefix(id, "operations.") {
		dashID = "dash.operations_kpi"
		dashTitle = "Dashboard KPI การเดินรถและความตรงต่อเวลา"
	} else if strings.HasPrefix(id, "hr.") {
		dashID = "dash.hr_workforce"
		dashTitle = "Dashboard กำลังคนแยกตามสังกัด"
	}

	srcTitle := fmt.Sprintf("ต้นทาง %s (%s · Bronze)", rec.Detail.SourceFormat, rec.Detail.Owner.Department)
	silverTitle := rec.Detail.Title + " (Silver)"
	goldTitle := rec.Detail.Title

	return &models.Lineage{
		DatasetID: id,
		Nodes: []models.LineageNode{
			{ID: srcID, Title: &srcTitle, Type: "source", Restricted: false},
			{ID: silverID, Title: &silverTitle, Type: "table", Restricted: false},
			{ID: id, Title: &goldTitle, Type: "table", Restricted: false},
			{ID: dashID, Title: &dashTitle, Type: "dashboard", Restricted: false},
		},
		Edges: []models.LineageEdge{
			{From: srcID, To: silverID},
			{From: silverID, To: id},
			{From: id, To: dashID},
		},
	}, nil
}

// Preview implements adapters.Query by reading up to `limit` rows from the demo CSV.
func (ca *CatalogAdapter) Preview(ctx context.Context, rec *adapters.CatalogRecord, cols []string, limit int) ([][]any, bool, error) {
	if rec.CSVPath == "" {
		// Synthetic dataset without CSV (e.g., budget.draft_2570)
		return [][]any{
			{"BG-2570-01", "โครงการพัฒนาโครงข่ายรถไฟฟ้า (ร่าง)", 12345.00},
		}, false, nil
	}
	f, err := os.Open(rec.CSVPath)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	header, err := reader.Read()
	if err != nil {
		return nil, false, err
	}
	idxMap := headerIndexMap(header)

	var rows [][]any
	truncated := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
		if len(rows) >= limit {
			truncated = true
			break
		}
		rows = append(rows, projectRow(record, cols, idxMap))
	}
	return rows, truncated, nil
}

// Stream implements adapters.Query by streaming all rows sequentially from the demo CSV.
func (ca *CatalogAdapter) Stream(ctx context.Context, rec *adapters.CatalogRecord, cols []string, w adapters.RowWriter) error {
	if rec.CSVPath == "" {
		return w([]any{"BG-2570-01", "โครงการพัฒนาโครงข่ายรถไฟฟ้า (ร่าง)", 12345.00})
	}
	f, err := os.Open(rec.CSVPath)
	if err != nil {
		return err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	header, err := reader.Read()
	if err != nil {
		return err
	}
	idxMap := headerIndexMap(header)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := w(projectRow(record, cols, idxMap)); err != nil {
			return err
		}
	}
}

func headerIndexMap(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		clean := strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")
		m[clean] = i
	}
	return m
}

func projectRow(record []string, cols []string, idxMap map[string]int) []any {
	row := make([]any, len(cols))
	for i, col := range cols {
		pos, ok := idxMap[col]
		if !ok || pos >= len(record) {
			row[i] = nil
			continue
		}
		row[i] = parseScalar(record[pos])
	}
	return row
}

func parseScalar(raw string) any {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s == "0" || !strings.HasPrefix(s, "0") {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && strings.Contains(s, ".") {
		return f
	}
	return s
}

func resolveCSVPath(demoDataDir, rel string) string {
	if rel == "" {
		return ""
	}
	trimmed := strings.TrimPrefix(rel, "demo-data/")
	return filepath.Join(demoDataDir, trimmed)
}

func loadDataDictionary(path string) map[int][]models.Column {
	res := make(map[int][]models.Column)
	if path == "" {
		return res
	}
	f, err := os.Open(path)
	if err != nil {
		return res
	}
	defer f.Close()
	r := csv.NewReader(f)
	_, err = r.Read() // header
	if err != nil {
		return res
	}
	for {
		rec, err := r.Read()
		if err != nil {
			break
		}
		if len(rec) < 11 {
			continue
		}
		no, err := strconv.Atoi(strings.TrimSpace(rec[0]))
		if err != nil {
			continue
		}
		col := models.Column{
			Name:         strings.TrimSpace(rec[5]),
			DataType:     normalizeDataType(strings.TrimSpace(rec[6])),
			Description:  strings.TrimSpace(rec[9]),
			Nullable:     strings.TrimSpace(rec[8]) != "ไม่ใช่",
			IsPrimaryKey: strings.EqualFold(strings.TrimSpace(rec[4]), "PK"),
			PII:          strings.TrimSpace(rec[10]) != "",
		}
		res[no] = append(res[no], col)
	}
	return res
}

func buildColumns(datasetNo int, csvPath string, dictCols map[int][]models.Column, piiSet map[string]bool) []models.Column {
	// Read actual CSV header so preview/download columns always align 1:1 with CSV files.
	dictByName := map[string]models.Column{}
	for _, c := range dictCols[datasetNo] {
		dictByName[c.Name] = c
	}

	var headers []string
	if csvPath != "" {
		if f, err := os.Open(csvPath); err == nil {
			r := csv.NewReader(f)
			if h, err := r.Read(); err == nil {
				headers = h
			}
			_ = f.Close()
		}
	}

	if len(headers) == 0 {
		cols := make([]models.Column, len(dictCols[datasetNo]))
		copy(cols, dictCols[datasetNo])
		for i := range cols {
			if piiSet[cols[i].Name] {
				cols[i].PII = true
			}
		}
		return cols
	}

	cols := make([]models.Column, 0, len(headers))
	for i, h := range headers {
		name := strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")
		if dc, ok := dictByName[name]; ok {
			if piiSet[name] {
				dc.PII = true
			}
			cols = append(cols, dc)
			continue
		}
		cols = append(cols, models.Column{
			Name:         name,
			DataType:     "varchar(255)",
			Description:  name,
			Nullable:     i > 0,
			IsPrimaryKey: i == 0 && strings.HasSuffix(strings.ToLower(name), "id"),
			PII:          piiSet[name],
		})
	}
	return cols
}

func normalizeDataType(t string) string {
	switch strings.ToLower(t) {
	case "number":
		return "bigint"
	case "decimal":
		return "decimal(14,2)"
	case "datetime":
		return "timestamp"
	case "date":
		return "date"
	default:
		return "varchar(255)"
	}
}

func matchesQuery(d models.DatasetDetail, qLower string) bool {
	tokens := strings.Fields(qLower)
	haystack := strings.ToLower(d.ID + " " + d.Title + " " + d.Description + " " + d.Category + " " + d.Owner.Department + " " + d.Owner.Name + " " + strings.Join(d.Tags, " "))
	for _, col := range d.Columns {
		haystack += " " + strings.ToLower(col.Name+" "+col.Description)
	}
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}

func deterministicQuality(datasetNo int, evalAt time.Time) *models.QualityScore {
	base := 91.0 + float64(datasetNo%8)*0.9
	round1 := func(v float64) float64 { return math.Round(v*10) / 10 }
	comp := round1(math.Min(99.8, base+4.1))
	acc := round1(math.Min(99.5, base+1.2))
	cons := round1(math.Min(99.5, base+2.3))
	timeL := round1(math.Min(99.0, base-2.0))
	val := round1(math.Min(99.5, base+1.8))
	overall := round1((comp + acc + cons + timeL + val) / 5.0)
	return &models.QualityScore{
		Overall: overall,
		Dimensions: models.QualityDimensions{
			Completeness: comp,
			Accuracy:     acc,
			Consistency:  cons,
			Timeliness:   timeL,
			Validity:     val,
		},
		EvaluatedAt: &evalAt,
	}
}

func buildTags(category, title, refresh string) []string {
	tags := []string{category}
	if refresh != "" {
		tags = append(tags, refresh)
	}
	for _, kw := range []string{"สายสีน้ำเงิน", "สายสีม่วง", "สายสีเหลือง", "สายสีชมพู", "ผู้โดยสาร", "รายได้", "ค่าโดยสาร", "ความตรงต่อเวลา", "บุคลากร"} {
		if strings.Contains(title, kw) {
			tags = append(tags, kw)
		}
	}
	return tags
}

func scheduleFor(refresh string) string {
	switch refresh {
	case "daily":
		return "daily 07:00 Asia/Bangkok"
	case "monthly":
		return "monthly day 1 06:00 Asia/Bangkok"
	case "quarterly":
		return "quarterly"
	case "yearly":
		return "yearly"
	default:
		return "on_change"
	}
}

func sourceFormatFor(datasetNo int) string {
	if datasetNo >= 16 && datasetNo <= 46 {
		return "Excel"
	}
	return "Database"
}

func departmentFullName(code string) string {
	switch code {
	case "ฝปก.":
		return "ฝ่ายปฏิบัติการ"
	case "ฝธด.":
		return "ฝ่ายธุรกิจและเดินรถ"
	case "ฝทบ.":
		return "ฝ่ายบริหารทรัพยากรบุคคล"
	case "ฝพธ.":
		return "ฝ่ายพัฒนาธุรกิจ"
	case "ฝนย.":
		return "ฝ่ายนโยบายและแผน"
	case "ฝพค.":
		return "ฝ่ายพัฒนาโครงการ"
	case "ฝจบ.":
		return "ฝ่ายจัดซื้อจัดจ้างและพัสดุ"
	case "สสอ.":
		return "สำนักสื่อสารองค์กร"
	default:
		return code
	}
}
