package repositories

import (
	"context"
	"time"

	"mrta/api-service/internal/models"
)

// NotificationRecord holds localized notification fields stored in DB/memory.
type NotificationRecord struct {
	ID           string
	UserID       string
	Type         string
	TitleTH      string
	TitleEN      string
	BodyTH       string
	BodyEN       string
	Link         *string
	ResourceType string
	ResourceID   string
	ReadAt       *time.Time
	CreatedAt    time.Time
}

func (n NotificationRecord) ToModel(lang string) models.Notification {
	title := n.TitleTH
	body := n.BodyTH
	if lang == "en" {
		if n.TitleEN != "" {
			title = n.TitleEN
		}
		if n.BodyEN != "" {
			body = n.BodyEN
		}
	}
	var res *models.NotificationResource
	if n.ResourceType != "" || n.ResourceID != "" {
		res = &models.NotificationResource{Type: n.ResourceType, ID: n.ResourceID}
	}
	return models.Notification{
		ID:        n.ID,
		Type:      n.Type,
		Title:     title,
		Body:      body,
		Link:      n.Link,
		Resource:  res,
		ReadAt:    n.ReadAt,
		CreatedAt: n.CreatedAt,
	}
}

type UserFilter struct {
	Q          string
	Role       string
	Department string
	Status     string
	Page       int
	PageSize   int
}

type AuditFilter struct {
	Actor        string
	Action       string
	ResourceType string
	From         *time.Time
	To           *time.Time
	Page         int
	PageSize     int
	All          bool // true when streaming CSV export
}

// Store defines the operational persistence layer implemented by both Postgres (GORM) and Memory stores.
type Store interface {
	Health(ctx context.Context) string

	// Users
	UpsertUser(ctx context.Context, u models.AdminUser, orgCode string) error
	GetUser(ctx context.Context, id string) (*models.AdminUser, error)
	ListUsers(ctx context.Context, f UserFilter) ([]models.AdminUser, int, error)
	SetUserRoles(ctx context.Context, id string, roles []string) (*models.AdminUser, error)
	CountUsersByRole(ctx context.Context) (map[string]int, error)
	FindUsersByRoleAndDept(ctx context.Context, role, dept string) ([]models.AdminUser, error)

	// Access Requests & Grants
	CreateAccessRequest(ctx context.Context, req models.AccessRequest, idempotencyKey string) (*models.AccessRequest, error)
	HasPendingRequest(ctx context.Context, requesterID, datasetID string) (*models.AccessRequest, error)
	GetAccessRequest(ctx context.Context, id string) (*models.AccessRequest, error)
	ListAccessRequests(ctx context.Context, requesterID string, ownedDatasetIDs []string, isAdmin bool, scope, status string, page, pageSize int) ([]models.AccessRequest, int, error)
	ApproveAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string, grant models.AccessGrant) (*models.AccessRequest, *models.AccessGrant, error)
	RejectAccessRequest(ctx context.Context, reqID string, reviewer models.UserRef, comment string) (*models.AccessRequest, error)
	ListUserGrants(ctx context.Context, userID, status string, page, pageSize int) ([]models.AccessGrant, int, error)
	GetActiveGrant(ctx context.Context, userID, datasetID string) (*models.AccessGrant, error)
	ListActiveGrantsForUser(ctx context.Context, userID string) ([]models.AccessGrant, error)
	GetGrant(ctx context.Context, id string) (*models.AccessGrant, error)
	RevokeGrant(ctx context.Context, id, revokedBy string) error

	// Notifications
	CreateNotification(ctx context.Context, n NotificationRecord) error
	ListNotifications(ctx context.Context, userID string, unreadOnly *bool, page, pageSize int) ([]NotificationRecord, int, int, error)
	MarkNotificationRead(ctx context.Context, userID, id string) (bool, error)
	MarkAllNotificationsRead(ctx context.Context, userID string) (int, error)

	// AI Sessions & Messages
	CreateAISession(ctx context.Context, userID, title, modelName string, expiresAt time.Time) (*models.AiSession, error)
	ListAISessions(ctx context.Context, userID string, page, pageSize int) ([]models.AiSession, int, error)
	GetAISession(ctx context.Context, userID, sessionID string) (*models.AiSession, error)
	UpdateAISessionTitle(ctx context.Context, sessionID, title string) error
	DeleteAISession(ctx context.Context, userID, sessionID string) (bool, error)
	CreateAIMessage(ctx context.Context, sessionID string, msg models.AiMessage) (*models.AiMessage, error)
	ListAIMessages(ctx context.Context, sessionID string, page, pageSize int) ([]models.AiMessage, int, error)
	RecordAIUsage(ctx context.Context, userID string, day time.Time, promptTokens, completionTokens int) error

	// Audit Logs
	CreateAuditLog(ctx context.Context, log models.AuditLog) error
	ListAuditLogs(ctx context.Context, f AuditFilter) ([]models.AuditLog, int, error)

	// Settings
	GetSettings(ctx context.Context) (*models.Settings, error)
	UpdateSettings(ctx context.Context, update models.SettingsUpdate, updatedBy string) (*models.Settings, error)
}
