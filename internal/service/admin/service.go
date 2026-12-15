package admin

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/policy"
)

type Service struct {
	store   repositories.Store
	idp     adapters.IdP
	catalog adapters.Catalog
	syncing atomic.Bool
}

func NewService(store repositories.Store, idp adapters.IdP, cat adapters.Catalog) *Service {
	return &Service{store: store, idp: idp, catalog: cat}
}

func (s *Service) GetMe(ctx context.Context, p models.Principal) (*models.Me, error) {
	grants, _ := s.store.ListActiveGrantsForUser(ctx, p.Sub)
	_, pendingTotal, _ := s.store.ListAccessRequests(ctx, p.Sub, nil, false, "mine", "pending", 1, 1)
	settings, _ := s.store.GetSettings(ctx)
	aiEnabled := true
	if settings != nil && settings.AIDailyTokenQuota <= 0 {
		aiEnabled = false
	}

	var dept *string
	if p.Department != "" {
		d := p.Department
		dept = &d
	}
	return &models.Me{
		User: models.MeUser{
			ID:          p.Sub,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			Email:       p.Email,
			Status:      "active",
		},
		Roles:      p.Roles,
		Department: dept,
		Permissions: models.MePermissions{
			MaxClassification: policy.MaxClassificationForRoles(p.Roles),
			CanRequestAccess:  true,
			CanReviewRequests: p.HasAnyRole(constants.RoleDataOwner, constants.RoleAdmin),
			IsAdmin:           p.HasRole(constants.RoleAdmin),
			ActiveGrants:      len(grants),
			PendingRequests:   pendingTotal,
			AIEnabled:         aiEnabled,
		},
	}, nil
}

func (s *Service) ListUsers(ctx context.Context, f repositories.UserFilter) ([]models.AdminUser, int, error) {
	if f.Role != "" && !constants.ValidRole(f.Role) {
		return nil, 0, responsex.Validation("role ไม่ถูกต้อง", "Invalid role filter", models.FieldError{
			Field: "role", Code: "invalid_enum", Message: "role ต้องเป็น viewer, analyst, data_owner หรือ admin",
		})
	}
	if f.Status != "" && f.Status != "active" && f.Status != "disabled" {
		return nil, 0, responsex.Validation("status ไม่ถูกต้อง", "Invalid status filter", models.FieldError{
			Field: "status", Code: "invalid_enum", Message: "status ต้องเป็น active หรือ disabled",
		})
	}
	return s.store.ListUsers(ctx, f)
}

func (s *Service) GetUser(ctx context.Context, userID string) (*models.AdminUserDetail, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, responsex.NotFound("ไม่พบผู้ใช้ที่ระบุ", "User not found")
	}
	grants, _ := s.store.ListActiveGrantsForUser(ctx, userID)
	activity, _, _ := s.store.ListAuditLogs(ctx, repositories.AuditFilter{Actor: userID, Page: 1, PageSize: 20})

	var owned []string
	if u.Department != nil {
		if recs, err := s.catalog.Search(ctx, adapters.CatalogSearchQuery{Owner: *u.Department}); err == nil {
			for _, r := range recs {
				owned = append(owned, r.Detail.ID)
			}
		}
	}

	return &models.AdminUserDetail{
		AdminUser:      *u,
		ActiveGrants:   grants,
		OwnedDatasets:  owned,
		RecentActivity: activity,
	}, nil
}

func (s *Service) SetUserRoles(ctx context.Context, actor models.Principal, userID string, in models.SetUserRolesRequest, ip, reqID string) (*models.AdminUser, error) {
	if len(in.Roles) == 0 {
		return nil, responsex.Validation("ต้องกำหนดอย่างน้อย 1 role", "At least one role is required", models.FieldError{
			Field: "roles", Code: "min_items", Message: "roles ต้องมีอย่างน้อย 1 รายการ",
		})
	}
	seen := map[string]bool{}
	var dedup []string
	for _, r := range in.Roles {
		if !constants.ValidRole(r) {
			return nil, responsex.Validation("role ไม่ถูกต้อง", "Invalid role", models.FieldError{
				Field: "roles", Code: "invalid_enum", Message: fmt.Sprintf("role %q ไม่ถูกต้อง", r),
			})
		}
		if !seen[r] {
			seen[r] = true
			dedup = append(dedup, r)
		}
	}

	// Admin cannot remove their own `admin` role (409 per OpenAPI spec).
	if userID == actor.Sub && !seen[constants.RoleAdmin] {
		return nil, responsex.Conflict("ผู้ดูแลระบบไม่สามารถถอด role admin ของตนเองได้", "Admin cannot remove their own admin role")
	}

	existing, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, responsex.NotFound("ไม่พบผู้ใช้ที่ระบุ", "User not found")
	}
	beforeRoles := existing.Roles

	if s.idp != nil {
		if err := s.idp.SetRoles(ctx, userID, dedup); err != nil {
			return nil, &responsex.AppError{
				Status:   502,
				Type:     constants.ProblemDependencyUnavailable,
				TitleTH:  "ไม่สามารถอัปเดตสิทธิ์ไปยัง Keycloak ได้",
				TitleEN:  "Failed to update roles in Keycloak",
				DetailTH: err.Error(),
				DetailEN: err.Error(),
			}
		}
	}

	updated, err := s.store.SetUserRoles(ctx, userID, dedup)
	if err != nil {
		return nil, err
	}

	id := userID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: actor.Sub, Username: actor.Username},
		Action:       "user.roles.update",
		ResourceType: "user",
		ResourceID:   &id,
		Result:       "success",
		IP:           ip,
		RequestID:    reqID,
		Details: map[string]any{
			"before": beforeRoles,
			"after":  dedup,
			"reason": in.Reason,
		},
	})
	return updated, nil
}

func (s *Service) SyncUsers(ctx context.Context, actor models.Principal, ip, reqID string) (*models.UserSyncResult, error) {
	if !s.syncing.CompareAndSwap(false, true) {
		return nil, responsex.Conflict("กำลัง sync ผู้ใช้อยู่ กรุณารอสักครู่", "User sync already in progress")
	}
	defer s.syncing.Store(false)

	started := time.Now().UTC()
	idpUsers, err := s.idp.ListUsers(ctx)
	if err != nil {
		return nil, &responsex.AppError{
			Status:   502,
			Type:     constants.ProblemDependencyUnavailable,
			TitleTH:  "Keycloak Admin API ไม่ตอบสนอง",
			TitleEN:  "Keycloak Admin API unavailable",
			DetailTH: err.Error(),
			DetailEN: err.Error(),
		}
	}

	res := &models.UserSyncResult{StartedAt: started}
	now := time.Now().UTC()
	for _, iu := range idpUsers {
		status := "active"
		if !iu.Active {
			status = "disabled"
		}
		var dept *string
		if iu.Department != "" {
			d := iu.Department
			dept = &d
		}
		existing, _ := s.store.GetUser(ctx, iu.ID)
		if existing == nil {
			res.Created++
		} else if existing.Status != status && status == "disabled" {
			res.Disabled++
		} else if existing.DisplayName != iu.DisplayName || existing.Email != iu.Email || !sameStringSlice(existing.Roles, iu.Roles) {
			res.Updated++
		} else {
			res.Unchanged++
		}
		_ = s.store.UpsertUser(ctx, models.AdminUser{
			ID:          iu.ID,
			Username:    iu.Username,
			DisplayName: iu.DisplayName,
			Email:       iu.Email,
			Department:  dept,
			Roles:       iu.Roles,
			Status:      status,
			SyncedAt:    &now,
		}, iu.OrgCode)
	}
	res.FinishedAt = time.Now().UTC()

	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   res.FinishedAt,
		Actor:        models.AuditActor{ID: actor.Sub, Username: actor.Username},
		Action:       "user.sync",
		ResourceType: "user",
		Result:       "success",
		IP:           ip,
		RequestID:    reqID,
		Details: map[string]any{
			"created":   res.Created,
			"updated":   res.Updated,
			"disabled":  res.Disabled,
			"unchanged": res.Unchanged,
		},
	})
	return res, nil
}

func (s *Service) ListRoles(ctx context.Context, lang string) ([]models.RoleInfo, error) {
	counts, _ := s.store.CountUsersByRole(ctx)
	label := func(th, en string) string {
		if lang == "en" {
			return en
		}
		return th
	}
	return []models.RoleInfo{
		{
			Name:              constants.RoleViewer,
			Label:             label("ผู้ใช้ทั่วไป", "Viewer"),
			MaxClassification: constants.ClassInternal,
			Permissions:       []string{"dataset.read_metadata", "dataset.preview", "dashboard.view", "ai.chat", "access.request"},
			UserCount:         counts[constants.RoleViewer],
		},
		{
			Name:              constants.RoleAnalyst,
			Label:             label("นักวิเคราะห์ข้อมูล", "Analyst"),
			MaxClassification: constants.ClassInternal,
			Permissions:       []string{"dataset.read_metadata", "dataset.preview", "dataset.download", "dashboard.view", "ai.chat", "access.request"},
			UserCount:         counts[constants.RoleAnalyst],
		},
		{
			Name:              constants.RoleDataOwner,
			Label:             label("เจ้าของข้อมูล", "Data Owner"),
			MaxClassification: constants.ClassConfidential,
			Permissions:       []string{"dataset.read_metadata", "dataset.preview", "dataset.download", "dashboard.view", "ai.chat", "access.request", "access.review"},
			UserCount:         counts[constants.RoleDataOwner],
		},
		{
			Name:              constants.RoleAdmin,
			Label:             label("ผู้ดูแลระบบ", "Administrator"),
			MaxClassification: constants.ClassConfidential,
			Permissions:       []string{"*"},
			UserCount:         counts[constants.RoleAdmin],
		},
	}, nil
}

func (s *Service) ValidateAuditFilter(f repositories.AuditFilter) error {
	if f.From != nil && f.To != nil {
		if f.To.Before(*f.From) {
			return responsex.Validation("ช่วงเวลาไม่ถูกต้อง", "Invalid time range", models.FieldError{
				Field: "to", Code: "invalid_range", Message: "to ต้องมากกว่าหรือเท่ากับ from",
			})
		}
		if f.To.Sub(*f.From) > 366*24*time.Hour {
			return responsex.Validation("ช่วงเวลาค้นหาต้องไม่เกิน 366 วัน", "Time range must not exceed 366 days", models.FieldError{
				Field: "from", Code: "range_too_large", Message: "ช่วงเวลาสูงสุด 366 วัน",
			})
		}
	}
	return nil
}

func (s *Service) ListAuditLogs(ctx context.Context, f repositories.AuditFilter) ([]models.AuditLog, int, error) {
	if err := s.ValidateAuditFilter(f); err != nil {
		return nil, 0, err
	}
	return s.store.ListAuditLogs(ctx, f)
}

func (s *Service) ExportAuditCSV(ctx context.Context, actor models.Principal, f repositories.AuditFilter, w io.Writer, ip, reqID string) error {
	if err := s.ValidateAuditFilter(f); err != nil {
		return err
	}
	f.All = true
	logs, _, err := s.store.ListAuditLogs(ctx, f)
	if err != nil {
		return err
	}

	// Write UTF-8 BOM + OpenAPI-specified CSV header.
	if _, err := w.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"occurred_at", "actor_id", "actor_username", "action", "resource_type", "resource_id", "result", "ip", "request_id", "details"})
	for _, a := range logs {
		resID := ""
		if a.ResourceID != nil {
			resID = *a.ResourceID
		}
		detBytes, _ := json.Marshal(a.Details)
		_ = cw.Write([]string{
			a.OccurredAt.UTC().Format(time.RFC3339),
			a.Actor.ID,
			a.Actor.Username,
			a.Action,
			a.ResourceType,
			resID,
			a.Result,
			a.IP,
			a.RequestID,
			string(detBytes),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}

	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: actor.Sub, Username: actor.Username},
		Action:       "audit.export",
		ResourceType: "audit",
		Result:       "success",
		IP:           ip,
		RequestID:    reqID,
		Details:      map[string]any{"rows": len(logs), "format": "csv"},
	})
	return nil
}

func (s *Service) GetSettings(ctx context.Context) (*models.Settings, error) {
	return s.store.GetSettings(ctx)
}

func (s *Service) UpdateSettings(ctx context.Context, actor models.Principal, in models.SettingsUpdate, ip, reqID string) (*models.Settings, error) {
	var errs []models.FieldError
	if in.ChatRetentionDays < 1 || in.ChatRetentionDays > 3650 {
		errs = append(errs, models.FieldError{Field: "chatRetentionDays", Code: "out_of_range", Message: "chatRetentionDays ต้องอยู่ระหว่าง 1–3650"})
	}
	if in.AIDailyTokenQuota < 0 {
		errs = append(errs, models.FieldError{Field: "aiDailyTokenQuota", Code: "out_of_range", Message: "aiDailyTokenQuota ต้องไม่ติดลบ"})
	}
	if in.PreviewRowLimit < 1 || in.PreviewRowLimit > 100 {
		errs = append(errs, models.FieldError{Field: "previewRowLimit", Code: "out_of_range", Message: "previewRowLimit ต้องอยู่ระหว่าง 1–100"})
	}
	if in.GuestTokenTTLSeconds < 60 || in.GuestTokenTTLSeconds > 3600 {
		errs = append(errs, models.FieldError{Field: "guestTokenTtlSeconds", Code: "out_of_range", Message: "guestTokenTtlSeconds ต้องอยู่ระหว่าง 60–3600"})
	}
	if len(errs) > 0 {
		return nil, responsex.Validation("ค่าตั้งระบบไม่ถูกต้อง", "Invalid system settings", errs...)
	}

	before, _ := s.store.GetSettings(ctx)
	updated, err := s.store.UpdateSettings(ctx, in, actor.Username)
	if err != nil {
		return nil, err
	}

	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: actor.Sub, Username: actor.Username},
		Action:       "setting.update",
		ResourceType: "setting",
		Result:       "success",
		IP:           ip,
		RequestID:    reqID,
		Details:      map[string]any{"before": before, "after": updated},
	})
	return updated, nil
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, v := range a {
		m[v]++
	}
	for _, v := range b {
		m[v]--
		if m[v] < 0 {
			return false
		}
	}
	return true
}
