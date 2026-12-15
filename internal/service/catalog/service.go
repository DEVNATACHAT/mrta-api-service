package catalog

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/xuri/excelize/v2"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/policy"
)

type Service struct {
	catalog adapters.Catalog
	query   adapters.Query
	store   repositories.Store
}

func NewService(cat adapters.Catalog, q adapters.Query, store repositories.Store) *Service {
	return &Service{catalog: cat, query: q, store: store}
}

func (s *Service) grantLookup(ctx context.Context) policy.GrantLookup {
	return policy.GrantLookupFunc(func(userID, datasetID string, action policy.Action) bool {
		g, err := s.store.GetActiveGrant(ctx, userID, datasetID)
		if err != nil || g == nil || g.Status != "active" {
			return false
		}
		if action == policy.ActionDownload {
			return g.AccessLevel == "download"
		}
		return g.AccessLevel == "preview" || g.AccessLevel == "download"
	})
}

func metaOf(rec adapters.CatalogRecord) policy.DatasetMeta {
	ownerUID := ""
	if rec.Detail.Owner.UserID != nil {
		ownerUID = *rec.Detail.Owner.UserID
	}
	return policy.DatasetMeta{
		ID:             rec.Detail.ID,
		Classification: rec.Detail.Classification,
		OwnerOrg:       rec.OwnerOrg,
		OwnerUserID:    ownerUID,
	}
}

func (s *Service) List(ctx context.Context, p models.Principal, q adapters.CatalogSearchQuery, page, pageSize int) ([]models.DatasetSummary, int, error) {
	recs, err := s.catalog.Search(ctx, q)
	if err != nil {
		if errors.Is(err, adapters.ErrCircuitOpen) {
			return nil, 0, responsex.DependencyUnavailable("บริการ OpenMetadata ไม่พร้อมใช้งานชั่วคราว", "Catalog service temporarily unavailable")
		}
		return nil, 0, err
	}

	gl := s.grantLookup(ctx)
	var visible []models.DatasetSummary
	for _, rec := range recs {
		dm := metaOf(rec)
		if !policy.Allow(p, dm, policy.ActionViewMeta, gl) {
			continue
		}
		activeGrant, _ := s.store.GetActiveGrant(ctx, p.Sub, rec.Detail.ID)
		pendingReq, _ := s.store.HasPendingRequest(ctx, p.Sub, rec.Detail.ID)
		access := policy.ResolveMyAccess(p, dm, activeGrant, pendingReq)

		var qScore *float64
		if rec.Detail.QualityScore != nil {
			v := rec.Detail.QualityScore.Overall
			qScore = &v
		}
		visible = append(visible, models.DatasetSummary{
			ID:              rec.Detail.ID,
			Title:           rec.Detail.Title,
			Description:     rec.Detail.Description,
			Category:        rec.Detail.Category,
			Classification:  rec.Detail.Classification,
			Owner:           rec.Detail.Owner,
			Tags:            rec.Detail.Tags,
			QualityScore:    qScore,
			LastRefreshedAt: rec.Detail.LastRefreshedAt,
			MyAccess:        access.Level,
		})
	}

	total := len(visible)
	start := (page - 1) * pageSize
	if start >= total {
		return []models.DatasetSummary{}, total, nil
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return visible[start:end], total, nil
}

func (s *Service) Get(ctx context.Context, p models.Principal, id string) (*models.DatasetDetail, error) {
	rec, err := s.catalog.Get(ctx, id)
	if err != nil {
		if errors.Is(err, adapters.ErrCircuitOpen) {
			return nil, responsex.DependencyUnavailable("บริการ OpenMetadata ไม่พร้อมใช้งานชั่วคราว", "Catalog service temporarily unavailable")
		}
		return nil, err
	}
	if rec == nil {
		return nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}

	dm := metaOf(*rec)
	if !policy.Allow(p, dm, policy.ActionViewMeta, s.grantLookup(ctx)) {
		// Hide existence of restricted secret datasets per design §13.
		return nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}

	activeGrant, _ := s.store.GetActiveGrant(ctx, p.Sub, rec.Detail.ID)
	pendingReq, _ := s.store.HasPendingRequest(ctx, p.Sub, rec.Detail.ID)
	detail := rec.Detail
	detail.MyAccess = policy.ResolveMyAccess(p, dm, activeGrant, pendingReq)
	return &detail, nil
}

func (s *Service) Lineage(ctx context.Context, p models.Principal, id string, depth int) (*models.Lineage, error) {
	rec, err := s.catalog.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil || !policy.Allow(p, metaOf(*rec), policy.ActionViewMeta, s.grantLookup(ctx)) {
		return nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}
	lin, err := s.catalog.Lineage(ctx, id, depth)
	if err != nil {
		return nil, err
	}
	if lin == nil {
		return nil, responsex.NotFound("ไม่พบข้อมูล lineage", "Lineage not found")
	}

	gl := s.grantLookup(ctx)
	for i := range lin.Nodes {
		if lin.Nodes[i].Type == "table" {
			if target, _ := s.catalog.Get(ctx, lin.Nodes[i].ID); target != nil {
				if !policy.Allow(p, metaOf(*target), policy.ActionViewMeta, gl) {
					lin.Nodes[i].Restricted = true
					lin.Nodes[i].Title = nil
				}
			}
		}
	}
	return lin, nil
}

func (s *Service) Preview(ctx context.Context, p models.Principal, id string, requestedLimit int, ip, reqID string) (*models.DatasetPreview, error) {
	rec, err := s.catalog.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec == nil || !policy.Allow(p, metaOf(*rec), policy.ActionViewMeta, s.grantLookup(ctx)) {
		return nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}

	dm := metaOf(*rec)
	if !policy.Allow(p, dm, policy.ActionPreview, s.grantLookup(ctx)) {
		s.audit(ctx, p, "dataset.preview", id, "denied", ip, reqID, map[string]any{
			"classification": rec.Detail.Classification,
			"reason":         "no_active_grant",
		})
		return nil, responsex.Forbidden(
			fmt.Sprintf("ชุดข้อมูลนี้เป็นชั้น %s ต้องยื่นคำขอสิทธิ์ก่อนดูตัวอย่างข้อมูล", rec.Detail.Classification),
			fmt.Sprintf("Dataset is classified as %s; an approved access grant is required to preview", rec.Detail.Classification),
		)
	}

	settings, _ := s.store.GetSettings(ctx)
	maxLimit := 100
	if settings != nil && settings.PreviewRowLimit > 0 && settings.PreviewRowLimit < maxLimit {
		maxLimit = settings.PreviewRowLimit
	}
	limit := requestedLimit
	if limit <= 0 || limit > maxLimit {
		limit = maxLimit
	}

	colNames := make([]string, len(rec.Detail.Columns))
	previewCols := make([]models.PreviewColumn, len(rec.Detail.Columns))
	for i, c := range rec.Detail.Columns {
		colNames[i] = c.Name
		previewCols[i] = models.PreviewColumn{Name: c.Name, DataType: c.DataType, PII: c.PII}
	}

	rawRows, truncated, err := s.query.Preview(ctx, rec, colNames, limit)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, responsex.QueryTimeout("คำสั่งดึงตัวอย่างข้อมูลใช้เวลานานเกินกำหนด", "Trino preview query timed out")
		}
		if errors.Is(err, adapters.ErrCircuitOpen) {
			return nil, responsex.DependencyUnavailable("บริการดึงข้อมูล Trino ไม่พร้อมใช้งานชั่วคราว", "Query service temporarily unavailable")
		}
		return nil, err
	}

	maskedRows, maskedCols := policy.MaskRows(rec.Detail.Columns, rawRows)
	s.audit(ctx, p, "dataset.preview", id, "success", ip, reqID, map[string]any{
		"rows":           len(maskedRows),
		"limit":          limit,
		"masked_columns": maskedCols,
	})

	return &models.DatasetPreview{
		DatasetID:     id,
		Columns:       previewCols,
		Rows:          maskedRows,
		RowCount:      len(maskedRows),
		Limit:         limit,
		Truncated:     truncated,
		MaskedColumns: maskedCols,
	}, nil
}

// DownloadPrepare validates authorization and returns the CatalogRecord + masked column names before streaming headers are written.
func (s *Service) DownloadPrepare(ctx context.Context, p models.Principal, id, format, ip, reqID string) (*adapters.CatalogRecord, []string, error) {
	if format != "csv" && format != "xlsx" {
		return nil, nil, responsex.Validation("รูปแบบไฟล์ไม่ถูกต้อง", "Invalid download format", models.FieldError{
			Field: "format", Code: "invalid_enum", Message: "format ต้องเป็น csv หรือ xlsx",
		})
	}
	rec, err := s.catalog.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if rec == nil || !policy.Allow(p, metaOf(*rec), policy.ActionViewMeta, s.grantLookup(ctx)) {
		return nil, nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}

	dm := metaOf(*rec)
	if !policy.Allow(p, dm, policy.ActionDownload, s.grantLookup(ctx)) {
		s.audit(ctx, p, "dataset.download", id, "denied", ip, reqID, map[string]any{
			"classification": rec.Detail.Classification,
			"format":         format,
			"reason":         "insufficient_permission",
		})
		return nil, nil, responsex.Forbidden(
			fmt.Sprintf("ชุดข้อมูลนี้เป็นชั้น %s ต้องมีสิทธิ์หรือยื่นคำขอสิทธิ์ก่อนดาวน์โหลด", rec.Detail.Classification),
			fmt.Sprintf("Insufficient permission to download %s dataset", rec.Detail.Classification),
		)
	}

	var maskedCols []string
	for _, c := range rec.Detail.Columns {
		if c.PII {
			maskedCols = append(maskedCols, c.Name)
		}
	}
	return rec, maskedCols, nil
}

// StreamDownload writes masked CSV (UTF-8 with BOM) or XLSX to w and records audit `dataset.download`.
func (s *Service) StreamDownload(ctx context.Context, p models.Principal, rec *adapters.CatalogRecord, format string, w io.Writer, ip, reqID string) error {
	colNames := make([]string, len(rec.Detail.Columns))
	piiTypes := make(map[int]string)
	var maskedCols []string
	for i, c := range rec.Detail.Columns {
		colNames[i] = c.Name
		if c.PII {
			piiTypes[i] = policy.InferPIIType(c)
			maskedCols = append(maskedCols, c.Name)
		}
	}

	rowCount := 0
	if format == "csv" {
		// UTF-8 BOM for Thai compatibility in Microsoft Excel.
		if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
			return err
		}
		cw := csv.NewWriter(w)
		if err := cw.Write(colNames); err != nil {
			return err
		}
		err := s.query.Stream(ctx, rec, colNames, func(row []any) error {
			strRow := make([]string, len(colNames))
			for i := range colNames {
				var v any
				if i < len(row) {
					v = row[i]
				}
				if pType, isPII := piiTypes[i]; isPII {
					strRow[i] = policy.MaskValue(v, pType)
				} else if v != nil {
					strRow[i] = fmt.Sprint(v)
				}
			}
			rowCount++
			return cw.Write(strRow)
		})
		cw.Flush()
		if err == nil {
			err = cw.Error()
		}
		if err != nil {
			return err
		}
	} else {
		f := excelize.NewFile()
		defer f.Close()
		sheet := "Data"
		f.SetSheetName("Sheet1", sheet)
		sw, err := f.NewStreamWriter(sheet)
		if err != nil {
			return err
		}
		hdr := make([]any, len(colNames))
		for i, n := range colNames {
			hdr[i] = n
		}
		if err := sw.SetRow("A1", hdr); err != nil {
			return err
		}
		err = s.query.Stream(ctx, rec, colNames, func(row []any) error {
			outRow := make([]any, len(colNames))
			for i := range colNames {
				var v any
				if i < len(row) {
					v = row[i]
				}
				if pType, isPII := piiTypes[i]; isPII {
					outRow[i] = policy.MaskValue(v, pType)
				} else {
					outRow[i] = v
				}
			}
			rowCount++
			cell, _ := excelize.CoordinatesToCellName(1, rowCount+1)
			return sw.SetRow(cell, outRow)
		})
		if err != nil {
			return err
		}
		if err := sw.Flush(); err != nil {
			return err
		}
		if err := f.Write(w); err != nil {
			return err
		}
	}

	s.audit(ctx, p, "dataset.download", rec.Detail.ID, "success", ip, reqID, map[string]any{
		"format":         format,
		"rows":           rowCount,
		"masked_columns": maskedCols,
	})
	return nil
}

// OwnedDatasetIDs returns dataset IDs owned by the principal's org/user (used by access review & admin detail).
func (s *Service) OwnedDatasetIDs(ctx context.Context, p models.Principal) []string {
	recs, err := s.catalog.Search(ctx, adapters.CatalogSearchQuery{})
	if err != nil {
		return nil
	}
	var ids []string
	for _, r := range recs {
		if policy.IsOwner(p, metaOf(r)) {
			ids = append(ids, r.Detail.ID)
		}
	}
	return ids
}

func (s *Service) audit(ctx context.Context, p models.Principal, action, datasetID, result, ip, reqID string, details map[string]any) {
	id := datasetID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
		Action:       action,
		ResourceType: "dataset",
		ResourceID:   &id,
		Result:       result,
		IP:           ip,
		RequestID:    reqID,
		Details:      details,
	})
}
