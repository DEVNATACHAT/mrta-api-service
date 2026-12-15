package dashboard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/policy"
)

type Service struct {
	bi    adapters.BI
	store repositories.Store
}

func NewService(bi adapters.BI, store repositories.Store) *Service {
	return &Service{bi: bi, store: store}
}

func (s *Service) canAccessDashboard(ctx context.Context, p models.Principal, d models.Dashboard) bool {
	if p.HasRole(constants.RoleAdmin) {
		return true
	}
	ownerOrg := ""
	if d.Owner != nil {
		ownerOrg = d.Owner.Department
	}
	dm := policy.DatasetMeta{ID: d.ID, Classification: d.Classification, OwnerOrg: ownerOrg}
	gl := policy.GrantLookupFunc(func(userID, _ string, action policy.Action) bool {
		for _, dsID := range d.DatasetIDs {
			if g, _ := s.store.GetActiveGrant(ctx, userID, dsID); g != nil && g.Status == "active" {
				return true
			}
		}
		return false
	})
	return policy.Allow(p, dm, policy.ActionPreview, gl)
}

func (s *Service) List(ctx context.Context, p models.Principal, q string, page, pageSize int) ([]models.Dashboard, int, error) {
	all, err := s.bi.List(ctx, q)
	if err != nil {
		if errors.Is(err, adapters.ErrCircuitOpen) {
			return nil, 0, responsex.DependencyUnavailable("บริการ Superset ไม่พร้อมใช้งานชั่วคราว", "BI service temporarily unavailable")
		}
		return nil, 0, err
	}
	var visible []models.Dashboard
	for _, d := range all {
		if d.Classification == constants.ClassSecret && !p.HasRole(constants.RoleAdmin) {
			continue
		}
		visible = append(visible, d)
	}
	total := len(visible)
	start := (page - 1) * pageSize
	if start >= total {
		return []models.Dashboard{}, total, nil
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return visible[start:end], total, nil
}

func (s *Service) Get(ctx context.Context, p models.Principal, id string) (*models.Dashboard, error) {
	d, err := s.bi.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, responsex.NotFound("ไม่พบ Dashboard ที่ระบุ", "Dashboard not found")
	}
	if !s.canAccessDashboard(ctx, p, *d) {
		return nil, responsex.Forbidden("ไม่มีสิทธิ์เข้าถึง Dashboard นี้", "Insufficient permission to view this dashboard")
	}
	return d, nil
}

func (s *Service) CreateGuestToken(ctx context.Context, p models.Principal, id, ip, reqID string) (*models.GuestToken, error) {
	d, err := s.bi.Get(ctx, id)
	if err != nil {
		return nil, &responsex.AppError{
			Status:   502,
			Type:     constants.ProblemDependencyUnavailable,
			TitleTH:  "Superset ไม่ตอบสนอง",
			TitleEN:  "Bad Gateway (Superset)",
			DetailTH: "ไม่สามารถเชื่อมต่อระบบ Dashboard ได้ชั่วคราว",
			DetailEN: "Failed to contact Superset",
		}
	}
	if d == nil {
		return nil, responsex.NotFound("ไม่พบ Dashboard ที่ระบุ", "Dashboard not found")
	}
	if !s.canAccessDashboard(ctx, p, *d) {
		s.audit(ctx, p, id, "denied", ip, reqID, map[string]any{"classification": d.Classification})
		return nil, responsex.Forbidden(
			fmt.Sprintf("ไม่มีสิทธิ์เปิดดู Dashboard ชั้น %s นี้", d.Classification),
			fmt.Sprintf("Forbidden to open %s dashboard", d.Classification),
		)
	}

	ttlSec := 300
	if settings, err := s.store.GetSettings(ctx); err == nil && settings != nil && settings.GuestTokenTTLSeconds > 0 {
		ttlSec = settings.GuestTokenTTLSeconds
	}

	// Compute RLS rules strictly on the server from the caller's principal & department.
	var rls []adapters.RLSClause
	if !p.HasRole(constants.RoleAdmin) && p.OrgCode != "" && d.Classification == constants.ClassConfidential {
		rls = append(rls, adapters.RLSClause{Clause: fmt.Sprintf("org_code = '%s'", p.OrgCode)})
	}

	tok, err := s.bi.GuestToken(ctx, d, p, rls, time.Duration(ttlSec)*time.Second)
	if err != nil {
		return nil, &responsex.AppError{
			Status:   502,
			Type:     constants.ProblemDependencyUnavailable,
			TitleTH:  "ไม่สามารถออก Guest Token จาก Superset ได้",
			TitleEN:  "Failed to issue Superset guest token",
			DetailTH: err.Error(),
			DetailEN: err.Error(),
		}
	}

	s.audit(ctx, p, id, "success", ip, reqID, map[string]any{
		"ttl_seconds": ttlSec,
		"rls_count":   len(rls),
	})
	return tok, nil
}

func (s *Service) audit(ctx context.Context, p models.Principal, dashID, result, ip, reqID string, details map[string]any) {
	id := dashID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
		Action:       "dashboard.view",
		ResourceType: "dashboard",
		ResourceID:   &id,
		Result:       result,
		IP:           ip,
		RequestID:    reqID,
		Details:      details,
	})
}
