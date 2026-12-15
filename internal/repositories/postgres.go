package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"mrta/api-service/internal/models"
)

// GORM models matching migrations/000001_init.up.sql

type userRow struct {
	ID          string         `gorm:"column:id;primaryKey"`
	Username    string         `gorm:"column:username;uniqueIndex"`
	DisplayName string         `gorm:"column:display_name"`
	Email       string         `gorm:"column:email"`
	Department  *string        `gorm:"column:department"`
	OrgCode     string         `gorm:"column:org_code"`
	Roles       pq.StringArray `gorm:"column:roles;type:text[]"`
	Status      string         `gorm:"column:status"`
	LastLoginAt *time.Time     `gorm:"column:last_login_at"`
	SyncedAt    *time.Time     `gorm:"column:synced_at"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
}

func (userRow) TableName() string { return "users" }

type accessRequestRow struct {
	ID                    string     `gorm:"column:id;primaryKey"`
	RequesterID           string     `gorm:"column:requester_id"`
	DatasetID             string     `gorm:"column:dataset_id"`
	DatasetTitle          string     `gorm:"column:dataset_title"`
	Classification        string     `gorm:"column:classification"`
	AccessLevel           string     `gorm:"column:access_level"`
	Purpose               string     `gorm:"column:purpose"`
	RequestedDurationDays int        `gorm:"column:requested_duration_days"`
	Status                string     `gorm:"column:status"`
	ReviewerID            *string    `gorm:"column:reviewer_id"`
	ReviewComment         *string    `gorm:"column:review_comment"`
	GrantID               *string    `gorm:"column:grant_id"`
	IdempotencyKey        *string    `gorm:"column:idempotency_key"`
	ReviewedAt            *time.Time `gorm:"column:reviewed_at"`
	CreatedAt             time.Time  `gorm:"column:created_at"`
}

func (accessRequestRow) TableName() string { return "access_requests" }

type accessGrantRow struct {
	ID           string     `gorm:"column:id;primaryKey"`
	UserID       string     `gorm:"column:user_id"`
	DatasetID    string     `gorm:"column:dataset_id"`
	DatasetTitle string     `gorm:"column:dataset_title"`
	AccessLevel  string     `gorm:"column:access_level"`
	RequestID    *string    `gorm:"column:request_id"`
	GrantedBy    string     `gorm:"column:granted_by"`
	GrantedAt    time.Time  `gorm:"column:granted_at"`
	ExpiresAt    time.Time  `gorm:"column:expires_at"`
	RevokedAt    *time.Time `gorm:"column:revoked_at"`
	RevokedBy    *string    `gorm:"column:revoked_by"`
}

func (accessGrantRow) TableName() string { return "access_grants" }

type notificationRow struct {
	ID           string     `gorm:"column:id;primaryKey"`
	UserID       string     `gorm:"column:user_id"`
	Type         string     `gorm:"column:type"`
	TitleTH      string     `gorm:"column:title_th"`
	TitleEN      string     `gorm:"column:title_en"`
	BodyTH       string     `gorm:"column:body_th"`
	BodyEN       string     `gorm:"column:body_en"`
	Link         *string    `gorm:"column:link"`
	ResourceType *string    `gorm:"column:resource_type"`
	ResourceID   *string    `gorm:"column:resource_id"`
	ReadAt       *time.Time `gorm:"column:read_at"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
}

func (notificationRow) TableName() string { return "notifications" }

type aiSessionRow struct {
	ID            string     `gorm:"column:id;primaryKey"`
	UserID        string     `gorm:"column:user_id"`
	Title         string     `gorm:"column:title"`
	Model         string     `gorm:"column:model"`
	ExpiresAt     time.Time  `gorm:"column:expires_at"`
	DeletedAt     *time.Time `gorm:"column:deleted_at"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	LastMessageAt *time.Time `gorm:"column:last_message_at"`
}

func (aiSessionRow) TableName() string { return "ai_sessions" }

type aiMessageRow struct {
	ID               string    `gorm:"column:id;primaryKey"`
	SessionID        string    `gorm:"column:session_id"`
	Role             string    `gorm:"column:role"`
	Content          string    `gorm:"column:content"`
	Status           string    `gorm:"column:status"`
	Model            *string   `gorm:"column:model"`
	Sources          []byte    `gorm:"column:sources;type:jsonb"`
	PromptTokens     *int      `gorm:"column:prompt_tokens"`
	CompletionTokens *int      `gorm:"column:completion_tokens"`
	LatencyMs        *int      `gorm:"column:latency_ms"`
	CreatedAt        time.Time `gorm:"column:created_at"`
}

func (aiMessageRow) TableName() string { return "ai_messages" }

type auditLogRow struct {
	ID            string    `gorm:"column:id;primaryKey"`
	OccurredAt    time.Time `gorm:"column:occurred_at"`
	ActorID       *string   `gorm:"column:actor_id"`
	ActorUsername string    `gorm:"column:actor_username"`
	Action        string    `gorm:"column:action"`
	ResourceType  string    `gorm:"column:resource_type"`
	ResourceID    *string   `gorm:"column:resource_id"`
	Result        string    `gorm:"column:result"`
	IP            string    `gorm:"column:ip"`
	RequestID     string    `gorm:"column:request_id"`
	Details       []byte    `gorm:"column:details;type:jsonb"`
}

func (auditLogRow) TableName() string { return "audit_logs" }

type settingRow struct {
	Key       string    `gorm:"column:key;primaryKey"`
	Value     []byte    `gorm:"column:value;type:jsonb"`
	UpdatedBy string    `gorm:"column:updated_by"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (settingRow) TableName() string { return "settings" }

// PostgresStore implements Store using GORM + PostgreSQL 16.
type PostgresStore struct {
	db *gorm.DB
}

func NewPostgresStore(dsn string) (*PostgresStore, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Health(ctx context.Context) string {
	sqlDB, err := s.db.DB()
	if err != nil {
		return "down"
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(pingCtx); err != nil {
		return "down"
	}
	return "ok"
}

func (s *PostgresStore) UpsertUser(ctx context.Context, u models.AdminUser, orgCode string) error {
	row := userRow{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Email:       u.Email,
		Department:  u.Department,
		OrgCode:     orgCode,
		Roles:       pq.StringArray(u.Roles),
		Status:      u.Status,
		LastLoginAt: u.LastLoginAt,
		SyncedAt:    u.SyncedAt,
		CreatedAt:   time.Now().UTC(),
	}
	if row.Status == "" {
		row.Status = "active"
	}
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *PostgresStore) GetUser(ctx context.Context, id string) (*models.AdminUser, error) {
	var r userRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u := rowToAdminUser(r)
	return &u, nil
}

func (s *PostgresStore) ListUsers(ctx context.Context, f UserFilter) ([]models.AdminUser, int, error) {
	tx := s.db.WithContext(ctx).Model(&userRow{})
	if f.Q != "" {
		like := "%" + strings.ToLower(f.Q) + "%"
		tx = tx.Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ? OR LOWER(email) LIKE ?", like, like, like)
	}
	if f.Role != "" {
		tx = tx.Where("? = ANY(roles)", f.Role)
	}
	if f.Department != "" {
		tx = tx.Where("department = ? OR org_code = ?", f.Department, f.Department)
	}
	if f.Status != "" {
		tx = tx.Where("status = ?", f.Status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []userRow
	offset := (f.Page - 1) * f.PageSize
	if err := tx.Order("username ASC").Limit(f.PageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AdminUser, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowToAdminUser(r))
	}
	return out, int(total), nil
}

func (s *PostgresStore) SetUserRoles(ctx context.Context, id string, roles []string) (*models.AdminUser, error) {
	res := s.db.WithContext(ctx).Model(&userRow{}).Where("id = ?", id).Update("roles", pq.StringArray(roles))
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return s.GetUser(ctx, id)
}

func (s *PostgresStore) CountUsersByRole(ctx context.Context) (map[string]int, error) {
	var rows []userRow
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, r := range rows {
		for _, role := range r.Roles {
			counts[role]++
		}
	}
	return counts, nil
}

func (s *PostgresStore) FindUsersByRoleAndDept(ctx context.Context, role, dept string) ([]models.AdminUser, error) {
	tx := s.db.WithContext(ctx).Model(&userRow{}).Where("? = ANY(roles) AND status = 'active'", role)
	if dept != "" {
		tx = tx.Where("department = ? OR org_code = ?", dept, dept)
	}
	var rows []userRow
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]models.AdminUser, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowToAdminUser(r))
	}
	return out, nil
}

func (s *PostgresStore) CreateAccessRequest(ctx context.Context, req models.AccessRequest, idempotencyKey string) (*models.AccessRequest, error) {
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	var idem *string
	if idempotencyKey != "" {
		idem = &idempotencyKey
	}
	row := accessRequestRow{
		ID:                    req.ID,
		RequesterID:           req.Requester.ID,
		DatasetID:             req.DatasetID,
		DatasetTitle:          req.DatasetTitle,
		Classification:        req.Classification,
		AccessLevel:           req.AccessLevel,
		Purpose:               req.Purpose,
		RequestedDurationDays: req.RequestedDurationDays,
		Status:                req.Status,
		IdempotencyKey:        idem,
		CreatedAt:             req.CreatedAt,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	return &req, nil
}

func (s *PostgresStore) HasPendingRequest(ctx context.Context, requesterID, datasetID string) (*models.AccessRequest, error) {
	var row accessRequestRow
	err := s.db.WithContext(ctx).Where("requester_id = ? AND dataset_id = ? AND status = 'pending'", requesterID, datasetID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateRequest(ctx, row), nil
}

func (s *PostgresStore) GetAccessRequest(ctx context.Context, id string) (*models.AccessRequest, error) {
	var row accessRequestRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateRequest(ctx, row), nil
}

func (s *PostgresStore) ListAccessRequests(ctx context.Context, requesterID string, ownedDatasetIDs []string, isAdmin bool, scope, status string, page, pageSize int) ([]models.AccessRequest, int, error) {
	tx := s.db.WithContext(ctx).Model(&accessRequestRow{})
	if scope == "to-review" {
		if !isAdmin {
			if len(ownedDatasetIDs) == 0 {
				return []models.AccessRequest{}, 0, nil
			}
			tx = tx.Where("dataset_id IN ?", ownedDatasetIDs)
		}
	} else {
		tx = tx.Where("requester_id = ?", requesterID)
	}
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []accessRequestRow
	offset := (page - 1) * pageSize
	if err := tx.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AccessRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, *s.hydrateRequest(ctx, r))
	}
	return out, int(total), nil
}

func (s *PostgresStore) ApproveAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string, grant models.AccessGrant) (*models.AccessRequest, *models.AccessGrant, error) {
	if grant.ID == "" {
		grant.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&accessRequestRow{}).
			Where("id = ? AND status = 'pending'", reqID).
			Updates(map[string]any{
				"status":         "approved",
				"reviewer_id":    reviewer.ID,
				"review_comment": comment,
				"grant_id":       grant.ID,
				"reviewed_at":    now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		gRow := accessGrantRow{
			ID:           grant.ID,
			UserID:       grant.User.ID,
			DatasetID:    grant.DatasetID,
			DatasetTitle: grant.DatasetTitle,
			AccessLevel:  grant.AccessLevel,
			RequestID:    &reqID,
			GrantedBy:    reviewer.ID,
			GrantedAt:    grant.GrantedAt,
			ExpiresAt:    grant.ExpiresAt,
		}
		return tx.Create(&gRow).Error
	})
	if err != nil {
		return nil, nil, err
	}
	updatedReq, err := s.GetAccessRequest(ctx, reqID)
	if err != nil {
		return nil, nil, err
	}
	return updatedReq, &grant, nil
}

func (s *PostgresStore) RejectAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string) (*models.AccessRequest, error) {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&accessRequestRow{}).
		Where("id = ? AND status = 'pending'", reqID).
		Updates(map[string]any{
			"status":         "rejected",
			"reviewer_id":    reviewer.ID,
			"review_comment": comment,
			"reviewed_at":    now,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return s.GetAccessRequest(ctx, reqID)
}

func (s *PostgresStore) ListUserGrants(ctx context.Context, userID, status string, page, pageSize int) ([]models.AccessGrant, int, error) {
	tx := s.db.WithContext(ctx).Model(&accessGrantRow{}).Where("user_id = ?", userID)
	now := time.Now().UTC()
	switch status {
	case "active":
		tx = tx.Where("revoked_at IS NULL AND expires_at > ?", now)
	case "expired":
		tx = tx.Where("revoked_at IS NULL AND expires_at <= ?", now)
	case "revoked":
		tx = tx.Where("revoked_at IS NOT NULL")
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []accessGrantRow
	offset := (page - 1) * pageSize
	if err := tx.Order("granted_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AccessGrant, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.hydrateGrant(ctx, r))
	}
	return out, int(total), nil
}

func (s *PostgresStore) GetActiveGrant(ctx context.Context, userID, datasetID string) (*models.AccessGrant, error) {
	var row accessGrantRow
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND dataset_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, datasetID, time.Now().UTC()).
		Order("expires_at DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g := s.hydrateGrant(ctx, row)
	return &g, nil
}

func (s *PostgresStore) ListActiveGrantsForUser(ctx context.Context, userID string) ([]models.AccessGrant, error) {
	var rows []accessGrantRow
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, time.Now().UTC()).
		Order("granted_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]models.AccessGrant, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.hydrateGrant(ctx, r))
	}
	return out, nil
}

func (s *PostgresStore) GetGrant(ctx context.Context, id string) (*models.AccessGrant, error) {
	var row accessGrantRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g := s.hydrateGrant(ctx, row)
	return &g, nil
}

func (s *PostgresStore) RevokeGrant(ctx context.Context, id, revokedBy string) error {
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Model(&accessGrantRow{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Updates(map[string]any{"revoked_at": now, "revoked_by": revokedBy}).Error
}

func (s *PostgresStore) CreateNotification(ctx context.Context, n NotificationRecord) error {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	var resType, resID *string
	if n.ResourceType != "" {
		resType = &n.ResourceType
	}
	if n.ResourceID != "" {
		resID = &n.ResourceID
	}
	row := notificationRow{
		ID:           n.ID,
		UserID:       n.UserID,
		Type:         n.Type,
		TitleTH:      n.TitleTH,
		TitleEN:      n.TitleEN,
		BodyTH:       n.BodyTH,
		BodyEN:       n.BodyEN,
		Link:         n.Link,
		ResourceType: resType,
		ResourceID:   resID,
		ReadAt:       n.ReadAt,
		CreatedAt:    n.CreatedAt,
	}
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *PostgresStore) ListNotifications(ctx context.Context, userID string, unreadOnly *bool, page, pageSize int) ([]NotificationRecord, int, int, error) {
	var unreadCount int64
	if err := s.db.WithContext(ctx).Model(&notificationRow{}).Where("user_id = ? AND read_at IS NULL", userID).Count(&unreadCount).Error; err != nil {
		return nil, 0, 0, err
	}
	tx := s.db.WithContext(ctx).Model(&notificationRow{}).Where("user_id = ?", userID)
	if unreadOnly != nil && *unreadOnly {
		tx = tx.Where("read_at IS NULL")
	} else if unreadOnly != nil && !*unreadOnly {
		tx = tx.Where("read_at IS NOT NULL")
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, 0, err
	}
	var rows []notificationRow
	offset := (page - 1) * pageSize
	if err := tx.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, 0, err
	}
	out := make([]NotificationRecord, 0, len(rows))
	for _, r := range rows {
		rec := NotificationRecord{
			ID:        r.ID,
			UserID:    r.UserID,
			Type:      r.Type,
			TitleTH:   r.TitleTH,
			TitleEN:   r.TitleEN,
			BodyTH:    r.BodyTH,
			BodyEN:    r.BodyEN,
			Link:      r.Link,
			ReadAt:    r.ReadAt,
			CreatedAt: r.CreatedAt,
		}
		if r.ResourceType != nil {
			rec.ResourceType = *r.ResourceType
		}
		if r.ResourceID != nil {
			rec.ResourceID = *r.ResourceID
		}
		out = append(out, rec)
	}
	return out, int(total), int(unreadCount), nil
}

func (s *PostgresStore) MarkNotificationRead(ctx context.Context, userID, id string) (bool, error) {
	var row notificationRow
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.ReadAt == nil {
		now := time.Now().UTC()
		if err := s.db.WithContext(ctx).Model(&notificationRow{}).Where("id = ?", id).Update("read_at", now).Error; err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *PostgresStore) MarkAllNotificationsRead(ctx context.Context, userID string) (int, error) {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&notificationRow{}).Where("user_id = ? AND read_at IS NULL", userID).Update("read_at", now)
	return int(res.RowsAffected), res.Error
}

func (s *PostgresStore) CreateAISession(ctx context.Context, userID, title, modelName string, expiresAt time.Time) (*models.AiSession, error) {
	id := uuid.NewString()
	now := time.Now().UTC()
	row := aiSessionRow{
		ID:        id,
		UserID:    userID,
		Title:     title,
		Model:     modelName,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	return &models.AiSession{
		ID:           id,
		Title:        title,
		MessageCount: 0,
		CreatedAt:    now,
		ExpiresAt:    expiresAt,
	}, nil
}

func (s *PostgresStore) ListAISessions(ctx context.Context, userID string, page, pageSize int) ([]models.AiSession, int, error) {
	tx := s.db.WithContext(ctx).Model(&aiSessionRow{}).Where("user_id = ? AND deleted_at IS NULL", userID)
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []aiSessionRow
	offset := (page - 1) * pageSize
	if err := tx.Order("COALESCE(last_message_at, created_at) DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AiSession, 0, len(rows))
	for _, r := range rows {
		var cnt int64
		_ = s.db.WithContext(ctx).Model(&aiMessageRow{}).Where("session_id = ?", r.ID).Count(&cnt).Error
		out = append(out, models.AiSession{
			ID:            r.ID,
			Title:         r.Title,
			MessageCount:  int(cnt),
			CreatedAt:     r.CreatedAt,
			LastMessageAt: r.LastMessageAt,
			ExpiresAt:     r.ExpiresAt,
		})
	}
	return out, int(total), nil
}

func (s *PostgresStore) GetAISession(ctx context.Context, userID, sessionID string) (*models.AiSession, error) {
	var r aiSessionRow
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ? AND deleted_at IS NULL", sessionID, userID).First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cnt int64
	_ = s.db.WithContext(ctx).Model(&aiMessageRow{}).Where("session_id = ?", r.ID).Count(&cnt).Error
	return &models.AiSession{
		ID:            r.ID,
		Title:         r.Title,
		MessageCount:  int(cnt),
		CreatedAt:     r.CreatedAt,
		LastMessageAt: r.LastMessageAt,
		ExpiresAt:     r.ExpiresAt,
	}, nil
}

func (s *PostgresStore) UpdateAISessionTitle(ctx context.Context, sessionID, title string) error {
	return s.db.WithContext(ctx).Model(&aiSessionRow{}).Where("id = ?", sessionID).Update("title", title).Error
}

func (s *PostgresStore) DeleteAISession(ctx context.Context, userID, sessionID string) (bool, error) {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&aiSessionRow{}).Where("id = ? AND user_id = ? AND deleted_at IS NULL", sessionID, userID).Update("deleted_at", now)
	return res.RowsAffected > 0, res.Error
}

func (s *PostgresStore) CreateAIMessage(ctx context.Context, sessionID string, msg models.AiMessage) (*models.AiMessage, error) {
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	srcJSON, _ := json.Marshal(msg.Sources)
	if len(srcJSON) == 0 {
		srcJSON = []byte("[]")
	}
	row := aiMessageRow{
		ID:        msg.ID,
		SessionID: sessionID,
		Role:      msg.Role,
		Content:   msg.Content,
		Status:    msg.Status,
		Model:     msg.Model,
		Sources:   srcJSON,
		LatencyMs: msg.LatencyMs,
		CreatedAt: msg.CreatedAt,
	}
	if row.Status == "" {
		row.Status = "completed"
	}
	if msg.Usage != nil {
		pt := msg.Usage.PromptTokens
		ct := msg.Usage.CompletionTokens
		row.PromptTokens = &pt
		row.CompletionTokens = &ct
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	_ = s.db.WithContext(ctx).Model(&aiSessionRow{}).Where("id = ?", sessionID).Update("last_message_at", msg.CreatedAt).Error
	return &msg, nil
}

func (s *PostgresStore) ListAIMessages(ctx context.Context, sessionID string, page, pageSize int) ([]models.AiMessage, int, error) {
	tx := s.db.WithContext(ctx).Model(&aiMessageRow{}).Where("session_id = ?", sessionID)
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []aiMessageRow
	offset := (page - 1) * pageSize
	if err := tx.Order("created_at ASC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AiMessage, 0, len(rows))
	for _, r := range rows {
		var sources []models.Source
		_ = json.Unmarshal(r.Sources, &sources)
		var usage *models.AiUsageStats
		if r.PromptTokens != nil || r.CompletionTokens != nil {
			u := models.AiUsageStats{}
			if r.PromptTokens != nil {
				u.PromptTokens = *r.PromptTokens
			}
			if r.CompletionTokens != nil {
				u.CompletionTokens = *r.CompletionTokens
			}
			usage = &u
		}
		out = append(out, models.AiMessage{
			ID:        r.ID,
			Role:      r.Role,
			Content:   r.Content,
			Status:    r.Status,
			Model:     r.Model,
			Sources:   sources,
			Usage:     usage,
			LatencyMs: r.LatencyMs,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, int(total), nil
}

func (s *PostgresStore) RecordAIUsage(ctx context.Context, userID string, day time.Time, promptTokens, completionTokens int) error {
	return s.db.WithContext(ctx).Exec(`
		INSERT INTO ai_usage (user_id, day, questions, prompt_tokens, completion_tokens)
		VALUES (?, ?, 1, ?, ?)
		ON CONFLICT (user_id, day)
		DO UPDATE SET
			questions = ai_usage.questions + 1,
			prompt_tokens = ai_usage.prompt_tokens + EXCLUDED.prompt_tokens,
			completion_tokens = ai_usage.completion_tokens + EXCLUDED.completion_tokens
	`, userID, day.Format("2006-01-02"), promptTokens, completionTokens).Error
}

func (s *PostgresStore) CreateAuditLog(ctx context.Context, log models.AuditLog) error {
	if log.ID == "" {
		log.ID = uuid.NewString()
	}
	if log.OccurredAt.IsZero() {
		log.OccurredAt = time.Now().UTC()
	}
	var actorID *string
	if log.Actor.ID != "" {
		if _, err := uuid.Parse(log.Actor.ID); err == nil {
			actorID = &log.Actor.ID
		}
	}
	detailsJSON, _ := json.Marshal(log.Details)
	if len(detailsJSON) == 0 {
		detailsJSON = []byte("{}")
	}
	row := auditLogRow{
		ID:            log.ID,
		OccurredAt:    log.OccurredAt,
		ActorID:       actorID,
		ActorUsername: log.Actor.Username,
		Action:        log.Action,
		ResourceType:  log.ResourceType,
		ResourceID:    log.ResourceID,
		Result:        log.Result,
		IP:            log.IP,
		RequestID:     log.RequestID,
		Details:       detailsJSON,
	}
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *PostgresStore) ListAuditLogs(ctx context.Context, f AuditFilter) ([]models.AuditLog, int, error) {
	tx := s.db.WithContext(ctx).Model(&auditLogRow{})
	if f.Actor != "" {
		tx = tx.Where("actor_username ILIKE ? OR CAST(actor_id AS TEXT) = ?", "%"+f.Actor+"%", f.Actor)
	}
	if f.Action != "" {
		tx = tx.Where("action = ?", f.Action)
	}
	if f.ResourceType != "" {
		tx = tx.Where("resource_type = ?", f.ResourceType)
	}
	if f.From != nil {
		tx = tx.Where("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		tx = tx.Where("occurred_at <= ?", *f.To)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []auditLogRow
	q := tx.Order("occurred_at DESC")
	if !f.All {
		offset := (f.Page - 1) * f.PageSize
		q = q.Limit(f.PageSize).Offset(offset)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]models.AuditLog, 0, len(rows))
	for _, r := range rows {
		var details map[string]any
		_ = json.Unmarshal(r.Details, &details)
		actor := models.AuditActor{Username: r.ActorUsername}
		if r.ActorID != nil {
			actor.ID = *r.ActorID
		}
		out = append(out, models.AuditLog{
			ID:           r.ID,
			OccurredAt:   r.OccurredAt,
			Actor:        actor,
			Action:       r.Action,
			ResourceType: r.ResourceType,
			ResourceID:   r.ResourceID,
			Result:       r.Result,
			IP:           r.IP,
			RequestID:    r.RequestID,
			Details:      details,
		})
	}
	return out, int(total), nil
}

func (s *PostgresStore) GetSettings(ctx context.Context) (*models.Settings, error) {
	var rows []settingRow
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := defaultSettings()
	for _, r := range rows {
		if r.UpdatedAt.After(out.UpdatedAt) {
			out.UpdatedAt = r.UpdatedAt
			out.UpdatedBy = r.UpdatedBy
		}
		switch r.Key {
		case "chatRetentionDays":
			_ = json.Unmarshal(r.Value, &out.ChatRetentionDays)
		case "aiDailyTokenQuota":
			_ = json.Unmarshal(r.Value, &out.AIDailyTokenQuota)
		case "previewRowLimit":
			_ = json.Unmarshal(r.Value, &out.PreviewRowLimit)
		case "guestTokenTtlSeconds":
			_ = json.Unmarshal(r.Value, &out.GuestTokenTTLSeconds)
		case "maintenanceMode":
			_ = json.Unmarshal(r.Value, &out.MaintenanceMode)
		}
	}
	return out, nil
}

func (s *PostgresStore) UpdateSettings(ctx context.Context, u models.SettingsUpdate, updatedBy string) (*models.Settings, error) {
	now := time.Now().UTC()
	pairs := map[string]any{
		"chatRetentionDays":    u.ChatRetentionDays,
		"aiDailyTokenQuota":    u.AIDailyTokenQuota,
		"previewRowLimit":      u.PreviewRowLimit,
		"guestTokenTtlSeconds": u.GuestTokenTTLSeconds,
		"maintenanceMode":      u.MaintenanceMode,
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for k, v := range pairs {
			b, _ := json.Marshal(v)
			row := settingRow{Key: k, Value: b, UpdatedBy: updatedBy, UpdatedAt: now}
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &models.Settings{
		SettingsUpdate: u,
		UpdatedAt:      now,
		UpdatedBy:      updatedBy,
	}, nil
}

func (s *PostgresStore) hydrateRequest(ctx context.Context, r accessRequestRow) *models.AccessRequest {
	req := &models.AccessRequest{
		ID:                    r.ID,
		DatasetID:             r.DatasetID,
		DatasetTitle:          r.DatasetTitle,
		Classification:        r.Classification,
		Requester:             s.lookupUserRef(ctx, r.RequesterID),
		AccessLevel:           r.AccessLevel,
		Purpose:               r.Purpose,
		RequestedDurationDays: r.RequestedDurationDays,
		Status:                r.Status,
		ReviewComment:         r.ReviewComment,
		GrantID:               r.GrantID,
		CreatedAt:             r.CreatedAt,
		ReviewedAt:            r.ReviewedAt,
	}
	if r.ReviewerID != nil {
		ref := s.lookupUserRef(ctx, *r.ReviewerID)
		req.Reviewer = &ref
	}
	return req
}

func (s *PostgresStore) hydrateGrant(ctx context.Context, r accessGrantRow) models.AccessGrant {
	status := "active"
	if r.RevokedAt != nil {
		status = "revoked"
	} else if !r.ExpiresAt.After(time.Now().UTC()) {
		status = "expired"
	}
	return models.AccessGrant{
		ID:           r.ID,
		DatasetID:    r.DatasetID,
		DatasetTitle: r.DatasetTitle,
		User:         s.lookupUserRef(ctx, r.UserID),
		AccessLevel:  r.AccessLevel,
		Status:       status,
		RequestID:    r.RequestID,
		GrantedBy:    s.lookupUserRef(ctx, r.GrantedBy),
		GrantedAt:    r.GrantedAt,
		ExpiresAt:    r.ExpiresAt,
		RevokedAt:    r.RevokedAt,
	}
}

func (s *PostgresStore) lookupUserRef(ctx context.Context, id string) models.UserRef {
	u, _ := s.GetUser(ctx, id)
	if u == nil {
		return models.UserRef{ID: id}
	}
	dept := ""
	if u.Department != nil {
		dept = *u.Department
	}
	return models.UserRef{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Department:  dept,
	}
}

func rowToAdminUser(r userRow) models.AdminUser {
	roles := make([]string, len(r.Roles))
	copy(roles, r.Roles)
	return models.AdminUser{
		ID:          r.ID,
		Username:    r.Username,
		DisplayName: r.DisplayName,
		Email:       r.Email,
		Department:  r.Department,
		Roles:       roles,
		Status:      r.Status,
		LastLoginAt: r.LastLoginAt,
		SyncedAt:    r.SyncedAt,
	}
}

func defaultSettings() *models.Settings {
	return &models.Settings{
		SettingsUpdate: models.SettingsUpdate{
			ChatRetentionDays:    90,
			AIDailyTokenQuota:    50000,
			PreviewRowLimit:      100,
			GuestTokenTTLSeconds: 300,
			MaintenanceMode:      false,
		},
		UpdatedAt: time.Now().UTC(),
		UpdatedBy: "system",
	}
}
