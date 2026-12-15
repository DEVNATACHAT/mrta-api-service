package access

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
	"mrta/api-service/internal/service/policy"
)

type Service struct {
	store   repositories.Store
	catalog adapters.Catalog
	limiter adapters.RateLimiter
}

func NewService(store repositories.Store, cat adapters.Catalog, limiter adapters.RateLimiter) *Service {
	return &Service{store: store, catalog: cat, limiter: limiter}
}

func (s *Service) Create(ctx context.Context, p models.Principal, in models.AccessRequestCreate, idempotencyKey, ip, reqID string) (*models.AccessRequest, error) {
	var errs []models.FieldError
	if strings.TrimSpace(in.DatasetID) == "" {
		errs = append(errs, models.FieldError{Field: "dataset_id", Code: "required", Message: "กรุณาระบุ dataset_id"})
	}
	if in.AccessLevel != "preview" && in.AccessLevel != "download" {
		errs = append(errs, models.FieldError{Field: "access_level", Code: "invalid_enum", Message: "access_level ต้องเป็น preview หรือ download"})
	}
	purposeLen := utf8.RuneCountInString(strings.TrimSpace(in.Purpose))
	if purposeLen < 10 || purposeLen > 1000 {
		errs = append(errs, models.FieldError{Field: "purpose", Code: "too_short", Message: "กรุณาระบุวัตถุประสงค์อย่างน้อย 10 ตัวอักษร (สูงสุด 1,000)"})
	}
	if in.RequestedDurationDays == 0 {
		in.RequestedDurationDays = 90
	}
	if in.RequestedDurationDays < 1 || in.RequestedDurationDays > 365 {
		errs = append(errs, models.FieldError{Field: "requested_duration_days", Code: "out_of_range", Message: "ระยะเวลาต้องอยู่ระหว่าง 1–365 วัน"})
	}
	if len(errs) > 0 {
		return nil, responsex.Validation(
			fmt.Sprintf("มีข้อมูล %d รายการไม่ผ่านการตรวจสอบ", len(errs)),
			fmt.Sprintf("%d field(s) failed validation", len(errs)),
			errs...,
		)
	}

	rec, err := s.catalog.Get(ctx, in.DatasetID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, responsex.NotFound("ไม่พบชุดข้อมูลที่ระบุ", "Dataset not found")
	}

	if existing, _ := s.store.HasPendingRequest(ctx, p.Sub, in.DatasetID); existing != nil {
		return nil, responsex.Conflict(
			"คุณมีคำขอสิทธิ์ที่อยู่ระหว่างรออนุมัติสำหรับชุดข้อมูลนี้แล้ว",
			"A pending access request for this dataset already exists",
		)
	}

	req := models.AccessRequest{
		ID:             uuid.NewString(),
		DatasetID:      rec.Detail.ID,
		DatasetTitle:   rec.Detail.Title,
		Classification: rec.Detail.Classification,
		Requester: models.UserRef{
			ID:          p.Sub,
			Username:    p.Username,
			DisplayName: p.DisplayName,
			Department:  p.Department,
		},
		AccessLevel:           in.AccessLevel,
		Purpose:               strings.TrimSpace(in.Purpose),
		RequestedDurationDays: in.RequestedDurationDays,
		Status:                "pending",
		CreatedAt:             time.Now().UTC(),
	}

	created, err := s.store.CreateAccessRequest(ctx, req, idempotencyKey)
	if err != nil {
		return nil, err
	}

	// Notify data_owners of owning department (or fallback to admins).
	reviewers, _ := s.store.FindUsersByRoleAndDept(ctx, constants.RoleDataOwner, rec.OwnerOrg)
	if len(reviewers) == 0 {
		reviewers, _ = s.store.FindUsersByRoleAndDept(ctx, constants.RoleAdmin, "")
	}
	link := "/access-requests"
	for _, rv := range reviewers {
		if rv.ID == p.Sub {
			continue
		}
		_ = s.store.CreateNotification(ctx, repositories.NotificationRecord{
			UserID:       rv.ID,
			Type:         "access_request.created",
			TitleTH:      "มีคำขอสิทธิ์ใหม่รอพิจารณา",
			TitleEN:      "New access request pending review",
			BodyTH:       fmt.Sprintf("%s ยื่นคำขอสิทธิ์ (%s) สำหรับ \"%s\"", p.DisplayName, in.AccessLevel, rec.Detail.Title),
			BodyEN:       fmt.Sprintf("%s requested %s access to %s", p.Username, in.AccessLevel, rec.Detail.ID),
			Link:         &link,
			ResourceType: "access_request",
			ResourceID:   created.ID,
			CreatedAt:    time.Now().UTC(),
		})
	}

	s.audit(ctx, p, "access.request", created.ID, "success", ip, reqID, map[string]any{
		"dataset_id":   created.DatasetID,
		"access_level": created.AccessLevel,
		"days":         created.RequestedDurationDays,
	})
	return created, nil
}

func (s *Service) List(ctx context.Context, p models.Principal, scope, status string, page, pageSize int) ([]models.AccessRequest, int, error) {
	if scope == "" {
		scope = "mine"
	}
	if scope != "mine" && scope != "to-review" {
		return nil, 0, responsex.Validation("scope ไม่ถูกต้อง", "Invalid scope", models.FieldError{
			Field: "scope", Code: "invalid_enum", Message: "scope ต้องเป็น mine หรือ to-review",
		})
	}
	if scope == "to-review" && !p.HasAnyRole(constants.RoleDataOwner, constants.RoleAdmin) {
		return nil, 0, responsex.Forbidden("เฉพาะ data_owner หรือ admin เท่านั้นที่ดูรายการรออนุมัติได้", "Only data_owner or admin can view review queue")
	}

	var ownedIDs []string
	if scope == "to-review" && !p.HasRole(constants.RoleAdmin) {
		if recs, err := s.catalog.Search(ctx, adapters.CatalogSearchQuery{}); err == nil {
			for _, r := range recs {
				dm := policy.DatasetMeta{ID: r.Detail.ID, Classification: r.Detail.Classification, OwnerOrg: r.OwnerOrg}
				if policy.IsOwner(p, dm) {
					ownedIDs = append(ownedIDs, r.Detail.ID)
				}
			}
		}
	}
	return s.store.ListAccessRequests(ctx, p.Sub, ownedIDs, p.HasRole(constants.RoleAdmin), scope, status, page, pageSize)
}

func (s *Service) Get(ctx context.Context, p models.Principal, id string) (*models.AccessRequest, error) {
	req, err := s.store.GetAccessRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, responsex.NotFound("ไม่พบคำขอสิทธิ์ที่ระบุ", "Access request not found")
	}
	if !s.canViewOrReview(ctx, p, req, false) {
		return nil, responsex.Forbidden("ไม่มีสิทธิ์ดูคำขอสิทธิ์นี้", "Forbidden to view this access request")
	}
	return req, nil
}

func (s *Service) Approve(ctx context.Context, p models.Principal, id string, in models.ApproveRequest, ip, reqID string) (*models.AccessRequest, *models.AccessGrant, error) {
	req, err := s.store.GetAccessRequest(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if req == nil {
		return nil, nil, responsex.NotFound("ไม่พบคำขอสิทธิ์ที่ระบุ", "Access request not found")
	}
	if req.Requester.ID == p.Sub {
		s.audit(ctx, p, "access.approve", id, "denied", ip, reqID, map[string]any{"reason": "self_approval_forbidden"})
		return nil, nil, responsex.Forbidden("ผู้ยื่นคำขอไม่สามารถอนุมัติคำขอของตนเองได้", "Requester cannot approve their own request")
	}
	if !s.canViewOrReview(ctx, p, req, true) {
		s.audit(ctx, p, "access.approve", id, "denied", ip, reqID, map[string]any{"reason": "not_owner_or_admin"})
		return nil, nil, responsex.Forbidden("เฉพาะเจ้าของชุดข้อมูลหรือผู้ดูแลระบบเท่านั้นที่อนุมัติได้", "Only dataset owner or admin can approve")
	}
	if req.Status != "pending" {
		return nil, nil, responsex.Conflict("คำขอนี้ไม่ได้อยู่ในสถานะ pending", "Access request is not in pending state")
	}

	level := req.AccessLevel
	if in.AccessLevel != "" {
		if in.AccessLevel != "preview" && in.AccessLevel != "download" {
			return nil, nil, responsex.Validation("access_level ไม่ถูกต้อง", "Invalid access_level", models.FieldError{
				Field: "access_level", Code: "invalid_enum", Message: "access_level ต้องเป็น preview หรือ download",
			})
		}
		level = in.AccessLevel
	}

	now := time.Now().UTC()
	exp := now.Add(time.Duration(req.RequestedDurationDays) * 24 * time.Hour)
	if in.ExpiresAt != nil {
		if !in.ExpiresAt.After(now) {
			return nil, nil, responsex.Validation("วันหมดอายุต้องอยู่ในอนาคต", "expires_at must be in the future", models.FieldError{
				Field: "expires_at", Code: "invalid_date", Message: "expires_at ต้องเป็นเวลาในอนาคต",
			})
		}
		exp = in.ExpiresAt.UTC()
	}

	reviewer := models.UserRef{ID: p.Sub, Username: p.Username, DisplayName: p.DisplayName, Department: p.Department}
	grant := models.AccessGrant{
		ID:           uuid.NewString(),
		DatasetID:    req.DatasetID,
		DatasetTitle: req.DatasetTitle,
		User:         req.Requester,
		AccessLevel:  level,
		Status:       "active",
		GrantedBy:    reviewer,
		GrantedAt:    now,
		ExpiresAt:    exp,
	}

	updatedReq, createdGrant, err := s.store.ApproveAccessRequest(ctx, id, reviewer, in.Comment, grant)
	if err != nil {
		return nil, nil, responsex.Conflict("ไม่สามารถอนุมัติคำขอได้ (สถานะอาจถูกเปลี่ยนแล้ว)", "Unable to approve request")
	}

	if s.limiter != nil {
		s.limiter.InvalidateGrantCache(ctx, req.Requester.ID, req.DatasetID)
	}

	link := "/datasets/" + req.DatasetID
	_ = s.store.CreateNotification(ctx, repositories.NotificationRecord{
		UserID:       req.Requester.ID,
		Type:         "access_request.approved",
		TitleTH:      "คำขอสิทธิ์ได้รับอนุมัติ",
		TitleEN:      "Access request approved",
		BodyTH:       fmt.Sprintf("คำขอเข้าถึง \"%s\" ได้รับอนุมัติ ถึง %s", req.DatasetTitle, exp.Format("2006-01-02")),
		BodyEN:       fmt.Sprintf("Your access request for %s was approved until %s", req.DatasetID, exp.Format("2006-01-02")),
		Link:         &link,
		ResourceType: "access_request",
		ResourceID:   id,
		CreatedAt:    now,
	})

	s.audit(ctx, p, "access.approve", id, "success", ip, reqID, map[string]any{
		"dataset_id":   req.DatasetID,
		"requester_id": req.Requester.ID,
		"grant_id":     createdGrant.ID,
		"access_level": level,
	})
	return updatedReq, createdGrant, nil
}

func (s *Service) Reject(ctx context.Context, p models.Principal, id string, in models.RejectRequest, ip, reqID string) (*models.AccessRequest, error) {
	if strings.TrimSpace(in.Comment) == "" {
		return nil, responsex.Validation("กรุณาระบุเหตุผลการปฏิเสธ", "Rejection comment is required", models.FieldError{
			Field: "comment", Code: "required", Message: "กรุณาระบุเหตุผลในการปฏิเสธคำขอ",
		})
	}
	req, err := s.store.GetAccessRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, responsex.NotFound("ไม่พบคำขอสิทธิ์ที่ระบุ", "Access request not found")
	}
	if !s.canViewOrReview(ctx, p, req, true) {
		s.audit(ctx, p, "access.reject", id, "denied", ip, reqID, map[string]any{"reason": "not_owner_or_admin"})
		return nil, responsex.Forbidden("เฉพาะเจ้าของชุดข้อมูลหรือผู้ดูแลระบบเท่านั้นที่ปฏิเสธได้", "Only dataset owner or admin can reject")
	}
	if req.Status != "pending" {
		return nil, responsex.Conflict("คำขอนี้ไม่ได้อยู่ในสถานะ pending", "Access request is not pending")
	}

	reviewer := models.UserRef{ID: p.Sub, Username: p.Username, DisplayName: p.DisplayName, Department: p.Department}
	updated, err := s.store.RejectAccessRequest(ctx, id, reviewer, strings.TrimSpace(in.Comment))
	if err != nil {
		return nil, responsex.Conflict("ไม่สามารถปฏิเสธคำขอได้", "Unable to reject request")
	}

	link := "/access-requests"
	_ = s.store.CreateNotification(ctx, repositories.NotificationRecord{
		UserID:       req.Requester.ID,
		Type:         "access_request.rejected",
		TitleTH:      "คำขอสิทธิ์ไม่ได้รับอนุมัติ",
		TitleEN:      "Access request rejected",
		BodyTH:       fmt.Sprintf("คำขอเข้าถึง \"%s\" ถูกปฏิเสธ: %s", req.DatasetTitle, in.Comment),
		BodyEN:       fmt.Sprintf("Your access request for %s was rejected: %s", req.DatasetID, in.Comment),
		Link:         &link,
		ResourceType: "access_request",
		ResourceID:   id,
		CreatedAt:    time.Now().UTC(),
	})

	s.audit(ctx, p, "access.reject", id, "success", ip, reqID, map[string]any{
		"dataset_id":   req.DatasetID,
		"requester_id": req.Requester.ID,
	})
	return updated, nil
}

func (s *Service) ListMyGrants(ctx context.Context, p models.Principal, status string, page, pageSize int) ([]models.AccessGrant, int, error) {
	if status != "" && status != "active" && status != "expired" && status != "revoked" {
		return nil, 0, responsex.Validation("status ไม่ถูกต้อง", "Invalid grant status", models.FieldError{
			Field: "status", Code: "invalid_enum", Message: "status ต้องเป็น active, expired หรือ revoked",
		})
	}
	return s.store.ListUserGrants(ctx, p.Sub, status, page, pageSize)
}

func (s *Service) RevokeGrant(ctx context.Context, p models.Principal, id, ip, reqID string) error {
	grant, err := s.store.GetGrant(ctx, id)
	if err != nil {
		return err
	}
	if grant == nil {
		return responsex.NotFound("ไม่พบสิทธิ์ที่ระบุ", "Access grant not found")
	}
	if grant.Status == "revoked" {
		return responsex.Conflict("สิทธิ์นี้ถูกเพิกถอนไปแล้ว", "Grant already revoked")
	}

	canRevoke := p.HasRole(constants.RoleAdmin) || grant.User.ID == p.Sub
	if !canRevoke && p.HasRole(constants.RoleDataOwner) {
		if rec, _ := s.catalog.Get(ctx, grant.DatasetID); rec != nil {
			canRevoke = policy.IsOwner(p, policy.DatasetMeta{ID: rec.Detail.ID, OwnerOrg: rec.OwnerOrg})
		}
	}
	if !canRevoke {
		s.audit(ctx, p, "access.revoke", id, "denied", ip, reqID, map[string]any{"dataset_id": grant.DatasetID})
		return responsex.Forbidden("ไม่มีสิทธิ์เพิกถอนสิทธิ์นี้", "Forbidden to revoke this grant")
	}

	if err := s.store.RevokeGrant(ctx, id, p.Sub); err != nil {
		return err
	}
	if s.limiter != nil {
		s.limiter.InvalidateGrantCache(ctx, grant.User.ID, grant.DatasetID)
	}

	if grant.User.ID != p.Sub {
		link := "/access-requests"
		_ = s.store.CreateNotification(ctx, repositories.NotificationRecord{
			UserID:       grant.User.ID,
			Type:         "access_grant.revoked",
			TitleTH:      "สิทธิ์การเข้าถึงข้อมูลถูกเพิกถอน",
			TitleEN:      "Access grant revoked",
			BodyTH:       fmt.Sprintf("สิทธิ์เข้าถึง \"%s\" ถูกเพิกถอนโดย %s", grant.DatasetTitle, p.DisplayName),
			BodyEN:       fmt.Sprintf("Your access grant for %s was revoked by %s", grant.DatasetID, p.Username),
			Link:         &link,
			ResourceType: "access_grant",
			ResourceID:   id,
			CreatedAt:    time.Now().UTC(),
		})
	}

	s.audit(ctx, p, "access.revoke", id, "success", ip, reqID, map[string]any{
		"dataset_id": grant.DatasetID,
		"user_id":    grant.User.ID,
	})
	return nil
}

func (s *Service) canViewOrReview(ctx context.Context, p models.Principal, req *models.AccessRequest, reviewOnly bool) bool {
	if p.HasRole(constants.RoleAdmin) {
		return true
	}
	if !reviewOnly && req.Requester.ID == p.Sub {
		return true
	}
	if p.HasRole(constants.RoleDataOwner) {
		if rec, _ := s.catalog.Get(ctx, req.DatasetID); rec != nil {
			return policy.IsOwner(p, policy.DatasetMeta{ID: rec.Detail.ID, OwnerOrg: rec.OwnerOrg})
		}
	}
	return false
}

func (s *Service) audit(ctx context.Context, p models.Principal, action, resID, result, ip, reqID string, details map[string]any) {
	rType := "access_request"
	if action == "access.revoke" {
		rType = "access_grant"
	}
	id := resID
	_ = s.store.CreateAuditLog(ctx, models.AuditLog{
		OccurredAt:   time.Now().UTC(),
		Actor:        models.AuditActor{ID: p.Sub, Username: p.Username},
		Action:       action,
		ResourceType: rType,
		ResourceID:   &id,
		Result:       result,
		IP:           ip,
		RequestID:    reqID,
		Details:      details,
	})
}
