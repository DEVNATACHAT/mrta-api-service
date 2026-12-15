package repositories

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// Fixed UUIDs for demo personas matching MRTA-wiki & web-portal personas.
const (
	DemoAdminID   = "11111111-1111-4111-8111-111111111101"
	DemoOwnerID   = "11111111-1111-4111-8111-111111111102"
	DemoAnalystID = "11111111-1111-4111-8111-111111111103"
	DemoViewerID  = "11111111-1111-4111-8111-111111111104"
	DemoHROwnerID = "11111111-1111-4111-8111-111111111105"
)

// MemoryStore is a thread-safe in-memory Store pre-seeded with realistic MRTA demo records.
type MemoryStore struct {
	mu            sync.RWMutex
	users         map[string]models.AdminUser
	userOrg       map[string]string
	requests      map[string]models.AccessRequest
	grants        map[string]models.AccessGrant
	notifications []NotificationRecord
	sessions      map[string]memorySession
	messages      map[string][]models.AiMessage
	auditLogs     []models.AuditLog
	settings      models.Settings
}

type memorySession struct {
	UserID  string
	Model   string
	Deleted bool
	Session models.AiSession
}

func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{
		users:    make(map[string]models.AdminUser),
		userOrg:  make(map[string]string),
		requests: make(map[string]models.AccessRequest),
		grants:   make(map[string]models.AccessGrant),
		sessions: make(map[string]memorySession),
		messages: make(map[string][]models.AiMessage),
		settings: *defaultSettings(),
	}
	s.seed()
	return s
}

func strPtr(v string) *string     { return &v }
func timePtr(t time.Time) *time.Time { return &t }

func (s *MemoryStore) seed() {
	now := time.Now().UTC()
	seedUsers := []struct {
		u   models.AdminUser
		org string
	}{
		{
			u: models.AdminUser{
				ID: DemoAdminID, Username: "admin1", DisplayName: "ศิริพร แสงทอง",
				Email: "siriporn.s@mrta.go.th", Department: strPtr("ฝทส."),
				Roles: []string{constants.RoleAdmin, constants.RoleDataOwner, constants.RoleAnalyst},
				Status: "active", LastLoginAt: timePtr(now.Add(-15 * time.Minute)), SyncedAt: timePtr(now),
			},
			org: "ฝทส.",
		},
		{
			u: models.AdminUser{
				ID: DemoOwnerID, Username: "owner1", DisplayName: "ประเสริฐ อินทร์แก้ว",
				Email: "prasert.i@mrta.go.th", Department: strPtr("ฝปก."),
				Roles: []string{constants.RoleDataOwner, constants.RoleAnalyst},
				Status: "active", LastLoginAt: timePtr(now.Add(-2 * time.Hour)), SyncedAt: timePtr(now),
			},
			org: "ฝปก.",
		},
		{
			u: models.AdminUser{
				ID: DemoHROwnerID, Username: "malee.t", DisplayName: "มาลี ทองดี",
				Email: "malee.t@mrta.go.th", Department: strPtr("ฝทบ."),
				Roles: []string{constants.RoleDataOwner},
				Status: "active", LastLoginAt: timePtr(now.Add(-3 * time.Hour)), SyncedAt: timePtr(now),
			},
			org: "ฝทบ.",
		},
		{
			u: models.AdminUser{
				ID: DemoAnalystID, Username: "analyst1", DisplayName: "นที สมใจ",
				Email: "natee.s@mrta.go.th", Department: strPtr("ฝทส."),
				Roles: []string{constants.RoleAnalyst},
				Status: "active", LastLoginAt: timePtr(now.Add(-30 * time.Minute)), SyncedAt: timePtr(now),
			},
			org: "ฝทส.",
		},
		{
			u: models.AdminUser{
				ID: DemoViewerID, Username: "viewer1", DisplayName: "ธนกร วงศ์ใหญ่",
				Email: "thanakorn.w@mrta.go.th", Department: strPtr("ฝรด."),
				Roles: []string{constants.RoleViewer},
				Status: "active", LastLoginAt: timePtr(now.Add(-5 * time.Hour)), SyncedAt: timePtr(now),
			},
			org: "ฝรด.",
		},
	}
	for _, item := range seedUsers {
		s.users[item.u.ID] = item.u
		s.userOrg[item.u.ID] = item.org
	}

	// Seed a pending access request so data_owner/admin review queue has realistic data immediately.
	reqID := "9c2d1e7a-3b4f-4a6c-8d9e-1f2a3b4c5d6e"
	s.requests[reqID] = models.AccessRequest{
		ID:                    reqID,
		DatasetID:             "hr.employees",
		DatasetTitle:          "ข้อมูลบุคลากร แยกตามสังกัด",
		Classification:        constants.ClassConfidential,
		Requester:             models.UserRef{ID: DemoViewerID, Username: "viewer1", DisplayName: "ธนกร วงศ์ใหญ่", Department: "ฝรด."},
		AccessLevel:           "preview",
		Purpose:               "จัดทำรายงานสรุปโครงสร้างอัตรากำลังคนแยกตามฝ่าย (ปกปิดข้อมูลส่วนบุคคล PII)",
		RequestedDurationDays: 90,
		Status:                "pending",
		CreatedAt:             now.Add(-6 * time.Hour),
	}

	// Seed a notification for owner1 & admin1.
	s.notifications = append(s.notifications,
		NotificationRecord{
			ID:           "1f2e3d4c-5b6a-4789-8a0b-c1d2e3f4a5b6",
			UserID:       DemoAdminID,
			Type:         "access_request.created",
			TitleTH:      "มีคำขอสิทธิ์ใหม่รอพิจารณา",
			TitleEN:      "New access request pending review",
			BodyTH:       "ธนกร วงศ์ใหญ่ ยื่นคำขอเข้าถึง \"ข้อมูลบุคลากร แยกตามสังกัด\" (preview)",
			BodyEN:       "viewer1 requested preview access to hr.employees",
			Link:         strPtr("/access-requests"),
			ResourceType: "access_request",
			ResourceID:   reqID,
			CreatedAt:    now.Add(-6 * time.Hour),
		},
		NotificationRecord{
			ID:           "2f2e3d4c-5b6a-4789-8a0b-c1d2e3f4a5b7",
			UserID:       DemoOwnerID,
			Type:         "dataset.refresh_failed",
			TitleTH:      "ตรวจสอบคุณภาพข้อมูลประจำวัน",
			TitleEN:      "Daily data quality check completed",
			BodyTH:       "ชุดข้อมูลผู้โดยสาร 4 สาย อัปเดตเรียบร้อยแล้ว คะแนนคุณภาพเฉลี่ย 94.2",
			BodyEN:       "4-line ridership datasets refreshed with average quality score 94.2",
			Link:         strPtr("/catalog/ridership.blue_line_daily"),
			ResourceType: "dataset",
			ResourceID:   "ridership.blue_line_daily",
			CreatedAt:    now.Add(-2 * time.Hour),
		},
	)

	// Seed an initial audit log entry.
	s.auditLogs = append(s.auditLogs, models.AuditLog{
		ID:           "8d7c6b5a-4f3e-4d2c-9b1a-0e9f8d7c6b5a",
		OccurredAt:   now.Add(-1 * time.Hour),
		Actor:        models.AuditActor{ID: DemoAnalystID, Username: "analyst1"},
		Action:       "dataset.preview",
		ResourceType: "dataset",
		ResourceID:   strPtr("ridership.blue_line_daily"),
		Result:       "success",
		IP:           "127.0.0.1",
		RequestID:    "req-seed-0001",
		Details:      map[string]any{"rows": 100, "masked_columns": []string{}},
	})
}

func (s *MemoryStore) Health(ctx context.Context) string { return "ok" }

func (s *MemoryStore) UpsertUser(ctx context.Context, u models.AdminUser, orgCode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.users[u.ID]; ok {
		if u.DisplayName == "" {
			u.DisplayName = existing.DisplayName
		}
		if u.Email == "" {
			u.Email = existing.Email
		}
		if u.Department == nil {
			u.Department = existing.Department
		}
		if len(u.Roles) == 0 {
			u.Roles = existing.Roles
		}
		if u.Status == "" {
			u.Status = existing.Status
		}
		if u.SyncedAt == nil {
			u.SyncedAt = existing.SyncedAt
		}
	}
	if u.Status == "" {
		u.Status = "active"
	}
	s.users[u.ID] = u
	if orgCode != "" {
		s.userOrg[u.ID] = orgCode
	}
	return nil
}

func (s *MemoryStore) GetUser(ctx context.Context, id string) (*models.AdminUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return nil, nil
	}
	cp := u
	return &cp, nil
}

func (s *MemoryStore) ListUsers(ctx context.Context, f UserFilter) ([]models.AdminUser, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.AdminUser
	qLower := strings.ToLower(f.Q)
	for _, u := range s.users {
		if qLower != "" && !strings.Contains(strings.ToLower(u.Username), qLower) &&
			!strings.Contains(strings.ToLower(u.DisplayName), qLower) &&
			!strings.Contains(strings.ToLower(u.Email), qLower) {
			continue
		}
		if f.Role != "" && !containsStr(u.Roles, f.Role) {
			continue
		}
		if f.Department != "" {
			dept := ""
			if u.Department != nil {
				dept = *u.Department
			}
			if dept != f.Department && s.userOrg[u.ID] != f.Department {
				continue
			}
		}
		if f.Status != "" && u.Status != f.Status {
			continue
		}
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })
	total := len(list)
	return paginateSlice(list, f.Page, f.PageSize), total, nil
}

func (s *MemoryStore) SetUserRoles(ctx context.Context, id string, roles []string) (*models.AdminUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return nil, nil
	}
	cpRoles := make([]string, len(roles))
	copy(cpRoles, roles)
	u.Roles = cpRoles
	s.users[id] = u
	cp := u
	return &cp, nil
}

func (s *MemoryStore) CountUsersByRole(ctx context.Context) (map[string]int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]int{}
	for _, u := range s.users {
		for _, r := range u.Roles {
			counts[r]++
		}
	}
	return counts, nil
}

func (s *MemoryStore) FindUsersByRoleAndDept(ctx context.Context, role, dept string) ([]models.AdminUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []models.AdminUser
	for _, u := range s.users {
		if u.Status != "active" || !containsStr(u.Roles, role) {
			continue
		}
		if dept != "" {
			d := ""
			if u.Department != nil {
				d = *u.Department
			}
			if d != dept && s.userOrg[u.ID] != dept {
				continue
			}
		}
		out = append(out, u)
	}
	return out, nil
}

func (s *MemoryStore) CreateAccessRequest(ctx context.Context, req models.AccessRequest, idempotencyKey string) (*models.AccessRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	s.requests[req.ID] = req
	cp := req
	return &cp, nil
}

func (s *MemoryStore) HasPendingRequest(ctx context.Context, requesterID, datasetID string) (*models.AccessRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.requests {
		if r.Requester.ID == requesterID && r.DatasetID == datasetID && r.Status == "pending" {
			cp := r
			return &cp, nil
		}
	}
	return nil, nil
}

func (s *MemoryStore) GetAccessRequest(ctx context.Context, id string) (*models.AccessRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.requests[id]
	if !ok {
		return nil, nil
	}
	cp := r
	return &cp, nil
}

func (s *MemoryStore) ListAccessRequests(ctx context.Context, requesterID string, ownedDatasetIDs []string, isAdmin bool, scope, status string, page, pageSize int) ([]models.AccessRequest, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	owned := map[string]bool{}
	for _, d := range ownedDatasetIDs {
		owned[d] = true
	}
	var list []models.AccessRequest
	for _, r := range s.requests {
		if scope == "to-review" {
			if !isAdmin && !owned[r.DatasetID] {
				continue
			}
		} else {
			if r.Requester.ID != requesterID {
				continue
			}
		}
		if status != "" && r.Status != status {
			continue
		}
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	total := len(list)
	return paginateSlice(list, page, pageSize), total, nil
}

func (s *MemoryStore) ApproveAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string, grant models.AccessGrant) (*models.AccessRequest, *models.AccessGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.requests[reqID]
	if !ok || r.Status != "pending" {
		return nil, nil, errors.New("not pending")
	}
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	r.Status = "approved"
	r.Reviewer = &reviewer
	if comment != "" {
		c := comment
		r.ReviewComment = &c
	}
	gID := grant.ID
	r.GrantID = &gID
	r.ReviewedAt = &now
	s.requests[reqID] = r

	grant.RequestID = &reqID
	s.grants[grant.ID] = grant
	cpReq := r
	cpGrant := grant
	return &cpReq, &cpGrant, nil
}

func (s *MemoryStore) RejectAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string) (*models.AccessRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.requests[reqID]
	if !ok || r.Status != "pending" {
		return nil, errors.New("not pending")
	}
	now := time.Now().UTC()
	r.Status = "rejected"
	r.Reviewer = &reviewer
	c := comment
	r.ReviewComment = &c
	r.ReviewedAt = &now
	s.requests[reqID] = r
	cp := r
	return &cp, nil
}

func computeGrantStatus(g models.AccessGrant) models.AccessGrant {
	if g.RevokedAt != nil {
		g.Status = "revoked"
	} else if !g.ExpiresAt.After(time.Now().UTC()) {
		g.Status = "expired"
	} else {
		g.Status = "active"
	}
	return g
}

func (s *MemoryStore) ListUserGrants(ctx context.Context, userID, status string, page, pageSize int) ([]models.AccessGrant, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.AccessGrant
	for _, g := range s.grants {
		if g.User.ID != userID {
			continue
		}
		g = computeGrantStatus(g)
		if status != "" && g.Status != status {
			continue
		}
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].GrantedAt.After(list[j].GrantedAt) })
	total := len(list)
	return paginateSlice(list, page, pageSize), total, nil
}

func (s *MemoryStore) GetActiveGrant(ctx context.Context, userID, datasetID string) (*models.AccessGrant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best *models.AccessGrant
	for _, g := range s.grants {
		if g.User.ID != userID || g.DatasetID != datasetID {
			continue
		}
		g = computeGrantStatus(g)
		if g.Status != "active" {
			continue
		}
		if best == nil || g.ExpiresAt.After(best.ExpiresAt) {
			cp := g
			best = &cp
		}
	}
	return best, nil
}

func (s *MemoryStore) ListActiveGrantsForUser(ctx context.Context, userID string) ([]models.AccessGrant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.AccessGrant
	for _, g := range s.grants {
		if g.User.ID != userID {
			continue
		}
		g = computeGrantStatus(g)
		if g.Status == "active" {
			list = append(list, g)
		}
	}
	return list, nil
}

func (s *MemoryStore) GetGrant(ctx context.Context, id string) (*models.AccessGrant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.grants[id]
	if !ok {
		return nil, nil
	}
	g = computeGrantStatus(g)
	return &g, nil
}

func (s *MemoryStore) RevokeGrant(ctx context.Context, id, revokedBy string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.grants[id]
	if !ok {
		return errors.New("not found")
	}
	now := time.Now().UTC()
	g.RevokedAt = &now
	g.Status = "revoked"
	s.grants[id] = g
	return nil
}

func (s *MemoryStore) CreateNotification(ctx context.Context, n NotificationRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now().UTC()
	}
	s.notifications = append(s.notifications, n)
	return nil
}

func (s *MemoryStore) ListNotifications(ctx context.Context, userID string, unreadOnly *bool, page, pageSize int) ([]NotificationRecord, int, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var all []NotificationRecord
	unread := 0
	for _, n := range s.notifications {
		if n.UserID != userID {
			continue
		}
		if n.ReadAt == nil {
			unread++
		}
		if unreadOnly != nil {
			if *unreadOnly && n.ReadAt != nil {
				continue
			}
			if !*unreadOnly && n.ReadAt == nil {
				continue
			}
		}
		all = append(all, n)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	total := len(all)
	return paginateSlice(all, page, pageSize), total, unread, nil
}

func (s *MemoryStore) MarkNotificationRead(ctx context.Context, userID, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.notifications {
		if s.notifications[i].ID == id && s.notifications[i].UserID == userID {
			if s.notifications[i].ReadAt == nil {
				now := time.Now().UTC()
				s.notifications[i].ReadAt = &now
			}
			return true, nil
		}
	}
	return false, nil
}

func (s *MemoryStore) MarkAllNotificationsRead(ctx context.Context, userID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	updated := 0
	for i := range s.notifications {
		if s.notifications[i].UserID == userID && s.notifications[i].ReadAt == nil {
			s.notifications[i].ReadAt = &now
			updated++
		}
	}
	return updated, nil
}

func (s *MemoryStore) CreateAISession(ctx context.Context, userID, title, modelName string, expiresAt time.Time) (*models.AiSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := uuid.NewString()
	now := time.Now().UTC()
	sess := models.AiSession{
		ID:           id,
		Title:        title,
		MessageCount: 0,
		CreatedAt:    now,
		ExpiresAt:    expiresAt,
	}
	s.sessions[id] = memorySession{UserID: userID, Model: modelName, Session: sess}
	return &sess, nil
}

func (s *MemoryStore) ListAISessions(ctx context.Context, userID string, page, pageSize int) ([]models.AiSession, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.AiSession
	for _, ms := range s.sessions {
		if ms.UserID != userID || ms.Deleted {
			continue
		}
		sess := ms.Session
		sess.MessageCount = len(s.messages[sess.ID])
		list = append(list, sess)
	}
	sort.Slice(list, func(i, j int) bool {
		ti := list[i].CreatedAt
		if list[i].LastMessageAt != nil {
			ti = *list[i].LastMessageAt
		}
		tj := list[j].CreatedAt
		if list[j].LastMessageAt != nil {
			tj = *list[j].LastMessageAt
		}
		return ti.After(tj)
	})
	total := len(list)
	return paginateSlice(list, page, pageSize), total, nil
}

func (s *MemoryStore) GetAISession(ctx context.Context, userID, sessionID string) (*models.AiSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ms, ok := s.sessions[sessionID]
	if !ok || ms.Deleted || ms.UserID != userID {
		return nil, nil
	}
	sess := ms.Session
	sess.MessageCount = len(s.messages[sessionID])
	return &sess, nil
}

func (s *MemoryStore) UpdateAISessionTitle(ctx context.Context, sessionID, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ms, ok := s.sessions[sessionID]; ok {
		ms.Session.Title = title
		s.sessions[sessionID] = ms
	}
	return nil
}

func (s *MemoryStore) DeleteAISession(ctx context.Context, userID, sessionID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms, ok := s.sessions[sessionID]
	if !ok || ms.Deleted || ms.UserID != userID {
		return false, nil
	}
	ms.Deleted = true
	s.sessions[sessionID] = ms
	return true, nil
}

func (s *MemoryStore) CreateAIMessage(ctx context.Context, sessionID string, msg models.AiMessage) (*models.AiMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	s.messages[sessionID] = append(s.messages[sessionID], msg)
	if ms, ok := s.sessions[sessionID]; ok {
		t := msg.CreatedAt
		ms.Session.LastMessageAt = &t
		ms.Session.MessageCount = len(s.messages[sessionID])
		s.sessions[sessionID] = ms
	}
	return &msg, nil
}

func (s *MemoryStore) ListAIMessages(ctx context.Context, sessionID string, page, pageSize int) ([]models.AiMessage, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	msgs := s.messages[sessionID]
	cp := make([]models.AiMessage, len(msgs))
	copy(cp, msgs)
	return paginateSlice(cp, page, pageSize), len(cp), nil
}

func (s *MemoryStore) RecordAIUsage(ctx context.Context, userID string, day time.Time, promptTokens, completionTokens int) error {
	return nil
}

func (s *MemoryStore) CreateAuditLog(ctx context.Context, log models.AuditLog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if log.ID == "" {
		log.ID = uuid.NewString()
	}
	if log.OccurredAt.IsZero() {
		log.OccurredAt = time.Now().UTC()
	}
	s.auditLogs = append(s.auditLogs, log)
	return nil
}

func (s *MemoryStore) ListAuditLogs(ctx context.Context, f AuditFilter) ([]models.AuditLog, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []models.AuditLog
	actorLower := strings.ToLower(f.Actor)
	for _, a := range s.auditLogs {
		if actorLower != "" && !strings.Contains(strings.ToLower(a.Actor.Username), actorLower) && a.Actor.ID != f.Actor {
			continue
		}
		if f.Action != "" && a.Action != f.Action {
			continue
		}
		if f.ResourceType != "" && a.ResourceType != f.ResourceType {
			continue
		}
		if f.From != nil && a.OccurredAt.Before(*f.From) {
			continue
		}
		if f.To != nil && a.OccurredAt.After(*f.To) {
			continue
		}
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].OccurredAt.After(list[j].OccurredAt) })
	total := len(list)
	if f.All {
		return list, total, nil
	}
	return paginateSlice(list, f.Page, f.PageSize), total, nil
}

func (s *MemoryStore) GetSettings(ctx context.Context) (*models.Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.settings
	return &cp, nil
}

func (s *MemoryStore) UpdateSettings(ctx context.Context, u models.SettingsUpdate, updatedBy string) (*models.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = models.Settings{
		SettingsUpdate: u,
		UpdatedAt:      time.Now().UTC(),
		UpdatedBy:      updatedBy,
	}
	cp := s.settings
	return &cp, nil
}

func containsStr(slice []string, want string) bool {
	for _, v := range slice {
		if v == want {
			return true
		}
	}
	return false
}

func paginateSlice[T any](items []T, page, pageSize int) []T {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []T{}
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}
