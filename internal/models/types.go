package models

import "time"

// Principal represents the authenticated user extracted from JWT (or dev persona).
type Principal struct {
	Sub         string   `json:"sub"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Email       string   `json:"email"`
	Department  string   `json:"department"`
	OrgCode     string   `json:"org_code"`
	Roles       []string `json:"roles"`
}

func (p Principal) HasRole(role string) bool {
	for _, r := range p.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func (p Principal) HasAnyRole(roles ...string) bool {
	for _, want := range roles {
		if p.HasRole(want) {
			return true
		}
	}
	return false
}

// PageMeta matches OpenAPI PageMeta schema.
type PageMeta struct {
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// Health matches OpenAPI Health schema.
type Health struct {
	Status  string            `json:"status"`
	Version string            `json:"version,omitempty"`
	Checks  map[string]string `json:"checks,omitempty"`
}

// UserRef matches OpenAPI UserRef schema.
type UserRef struct {
	ID          string `json:"id"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Department  string `json:"department,omitempty"`
}

// MeUser matches Me.user.
type MeUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email,omitempty"`
	Status      string `json:"status,omitempty"`
}

// MePermissions matches Me.permissions.
type MePermissions struct {
	MaxClassification string `json:"max_classification"`
	CanRequestAccess  bool   `json:"can_request_access"`
	CanReviewRequests bool   `json:"can_review_requests"`
	IsAdmin           bool   `json:"is_admin"`
	ActiveGrants      int    `json:"active_grants"`
	PendingRequests   int    `json:"pending_requests"`
	AIEnabled         bool   `json:"ai_enabled"`
}

// Me matches OpenAPI Me schema.
type Me struct {
	User        MeUser        `json:"user"`
	Roles       []string      `json:"roles"`
	Department  *string       `json:"department"`
	Permissions MePermissions `json:"permissions"`
}

// Owner matches OpenAPI Owner schema.
type Owner struct {
	Department string  `json:"department"`
	Name       string  `json:"name,omitempty"`
	UserID     *string `json:"user_id,omitempty"`
}

// DatasetSummary matches OpenAPI DatasetSummary schema.
type DatasetSummary struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Description     string     `json:"description,omitempty"`
	Category        string     `json:"category,omitempty"`
	Classification  string     `json:"classification"`
	Owner           Owner      `json:"owner"`
	Tags            []string   `json:"tags,omitempty"`
	QualityScore    *float64   `json:"quality_score"`
	LastRefreshedAt *time.Time `json:"last_refreshed_at"`
	MyAccess        string     `json:"my_access,omitempty"`
}

// Column matches OpenAPI Column schema.
type Column struct {
	Name         string `json:"name"`
	DataType     string `json:"data_type"`
	Description  string `json:"description,omitempty"`
	Nullable     bool   `json:"nullable"`
	IsPrimaryKey bool   `json:"is_primary_key"`
	PII          bool   `json:"pii"`
	PIIType      string `json:"-"` // internal hint: name|email|phone|date|other
}

// QualityDimensions matches OpenAPI QualityScore.dimensions.
type QualityDimensions struct {
	Completeness float64 `json:"completeness"`
	Accuracy     float64 `json:"accuracy"`
	Consistency  float64 `json:"consistency"`
	Timeliness   float64 `json:"timeliness"`
	Validity     float64 `json:"validity"`
}

// QualityScore matches OpenAPI QualityScore schema.
type QualityScore struct {
	Overall     float64           `json:"overall"`
	Dimensions  QualityDimensions `json:"dimensions"`
	EvaluatedAt *time.Time        `json:"evaluated_at,omitempty"`
}

// RefreshInfo matches OpenAPI DatasetDetail.refresh.
type RefreshInfo struct {
	Schedule        string     `json:"schedule,omitempty"`
	LastRefreshedAt *time.Time `json:"last_refreshed_at"`
	NextRefreshAt   *time.Time `json:"next_refresh_at"`
	Status          string     `json:"status,omitempty"`
}

// MyAccessDetail matches OpenAPI DatasetDetail.my_access.
type MyAccessDetail struct {
	Level            string     `json:"level"`
	CanPreview       bool       `json:"can_preview"`
	CanDownload      bool       `json:"can_download"`
	GrantID          *string    `json:"grant_id"`
	ExpiresAt        *time.Time `json:"expires_at"`
	PendingRequestID *string    `json:"pending_request_id"`
}

// DatasetDetail matches OpenAPI DatasetDetail schema.
type DatasetDetail struct {
	ID              string         `json:"id"`
	Title           string         `json:"title"`
	Description     string         `json:"description,omitempty"`
	Category        string         `json:"category,omitempty"`
	Classification  string         `json:"classification"`
	Owner           Owner          `json:"owner"`
	Tags            []string       `json:"tags,omitempty"`
	SourceFormat    string         `json:"source_format,omitempty"`
	TableFQN        string         `json:"table_fqn,omitempty"`
	Version         string         `json:"version,omitempty"`
	RowCount        *int64         `json:"row_count"`
	Columns         []Column       `json:"columns"`
	QualityScore    *QualityScore  `json:"quality_score"`
	Refresh         *RefreshInfo   `json:"refresh,omitempty"`
	MyAccess        MyAccessDetail `json:"my_access"`
	LastRefreshedAt *time.Time     `json:"last_refreshed_at,omitempty"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

// LineageNode matches OpenAPI Lineage.nodes[].
type LineageNode struct {
	ID         string  `json:"id"`
	Title      *string `json:"title"`
	Type       string  `json:"type"` // source|table|dashboard|pipeline
	Restricted bool    `json:"restricted"`
}

// LineageEdge matches OpenAPI Lineage.edges[].
type LineageEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Lineage matches OpenAPI Lineage schema.
type Lineage struct {
	DatasetID string        `json:"dataset_id"`
	Nodes     []LineageNode `json:"nodes"`
	Edges     []LineageEdge `json:"edges"`
}

// PreviewColumn matches OpenAPI DatasetPreview.columns[].
type PreviewColumn struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
	PII      bool   `json:"pii"`
}

// DatasetPreview matches OpenAPI DatasetPreview schema.
type DatasetPreview struct {
	DatasetID     string          `json:"dataset_id"`
	Columns       []PreviewColumn `json:"columns"`
	Rows          [][]any         `json:"rows"`
	RowCount      int             `json:"row_count"`
	Limit         int             `json:"limit"`
	Truncated     bool            `json:"truncated"`
	MaskedColumns []string        `json:"masked_columns"`
}

// Dashboard matches OpenAPI Dashboard schema.
type Dashboard struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Description    string    `json:"description,omitempty"`
	Classification string    `json:"classification"`
	Owner          *Owner    `json:"owner,omitempty"`
	DatasetIDs     []string  `json:"dataset_ids,omitempty"`
	ThumbnailURL   *string   `json:"thumbnail_url"`
	UpdatedAt      time.Time `json:"updated_at"`
	SupersetUUID   string    `json:"-"`
}

// GuestToken matches OpenAPI GuestToken schema.
type GuestToken struct {
	Token                 string    `json:"token"`
	ExpiresAt             time.Time `json:"expires_at"`
	SupersetDashboardUUID string    `json:"superset_dashboard_uuid"`
	SupersetDomain        string    `json:"superset_domain,omitempty"`
}

// AccessRequestCreate matches OpenAPI AccessRequestCreate schema.
type AccessRequestCreate struct {
	DatasetID             string `json:"dataset_id"`
	AccessLevel           string `json:"access_level"`
	Purpose               string `json:"purpose"`
	RequestedDurationDays int    `json:"requested_duration_days"`
}

// AccessRequest matches OpenAPI AccessRequest schema.
type AccessRequest struct {
	ID                    string     `json:"id"`
	DatasetID             string     `json:"dataset_id"`
	DatasetTitle          string     `json:"dataset_title,omitempty"`
	Classification        string     `json:"classification,omitempty"`
	Requester             UserRef    `json:"requester"`
	AccessLevel           string     `json:"access_level"`
	Purpose               string     `json:"purpose"`
	RequestedDurationDays int        `json:"requested_duration_days"`
	Status                string     `json:"status"`
	Reviewer              *UserRef   `json:"reviewer"`
	ReviewComment         *string    `json:"review_comment"`
	GrantID               *string    `json:"grant_id"`
	CreatedAt             time.Time  `json:"created_at"`
	ReviewedAt            *time.Time `json:"reviewed_at"`
}

// ApproveRequest matches OpenAPI ApproveRequest schema.
type ApproveRequest struct {
	Comment     string     `json:"comment,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	AccessLevel string     `json:"access_level,omitempty"`
}

// RejectRequest matches OpenAPI RejectRequest schema.
type RejectRequest struct {
	Comment string `json:"comment"`
}

// AccessGrant matches OpenAPI AccessGrant schema.
type AccessGrant struct {
	ID           string     `json:"id"`
	DatasetID    string     `json:"dataset_id"`
	DatasetTitle string     `json:"dataset_title,omitempty"`
	User         UserRef    `json:"user"`
	AccessLevel  string     `json:"access_level"`
	Status       string     `json:"status"`
	RequestID    *string    `json:"request_id"`
	GrantedBy    UserRef    `json:"granted_by"`
	GrantedAt    time.Time  `json:"granted_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	RevokedAt    *time.Time `json:"revoked_at"`
}

// NotificationResource matches Notification.resource.
type NotificationResource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Notification matches OpenAPI Notification schema.
type Notification struct {
	ID        string                `json:"id"`
	Type      string                `json:"type"`
	Title     string                `json:"title"`
	Body      string                `json:"body,omitempty"`
	Link      *string               `json:"link"`
	Resource  *NotificationResource `json:"resource,omitempty"`
	ReadAt    *time.Time            `json:"read_at"`
	CreatedAt time.Time             `json:"created_at"`
}

// AiSessionCreate matches OpenAPI AiSessionCreate schema.
type AiSessionCreate struct {
	Title string `json:"title,omitempty"`
}

// AiSession matches OpenAPI AiSession schema.
type AiSession struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	MessageCount  int        `json:"message_count"`
	CreatedAt     time.Time  `json:"created_at"`
	LastMessageAt *time.Time `json:"last_message_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
}

// AiMessageCreate matches OpenAPI AiMessageCreate schema.
type AiMessageCreate struct {
	Content    string   `json:"content"`
	DatasetIDs []string `json:"dataset_ids,omitempty"`
}

// Source matches OpenAPI Source schema.
type Source struct {
	DatasetID      string `json:"dataset_id"`
	Title          string `json:"title"`
	Classification string `json:"classification"`
	Snippet        string `json:"snippet,omitempty"`
	DocID          string `json:"doc_id"`
}

// AiUsageStats matches OpenAPI AiMessage.usage / SseDone.usage.
type AiUsageStats struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// AiMessage matches OpenAPI AiMessage schema.
type AiMessage struct {
	ID        string        `json:"id"`
	Role      string        `json:"role"`
	Content   string        `json:"content"`
	Status    string        `json:"status,omitempty"`
	Model     *string       `json:"model"`
	Sources   []Source      `json:"sources,omitempty"`
	Usage     *AiUsageStats `json:"usage"`
	LatencyMs *int          `json:"latency_ms"`
	CreatedAt time.Time     `json:"created_at"`
}

// SSE payloads matching OpenAPI SseMeta, SseToken, SseDone, SseError.
type SseMeta struct {
	MessageID string `json:"message_id"`
	Model     string `json:"model"`
}

type SseToken struct {
	Text string `json:"text"`
}

type SseDone struct {
	Usage     AiUsageStats `json:"usage"`
	LatencyMs int          `json:"latency_ms"`
}

type SseError struct {
	Problem Problem `json:"problem"`
}

// AiQuota matches OpenAPI AiQuota schema.
type AiQuota struct {
	DailyTokenLimit int       `json:"daily_token_limit"`
	UsedTokens      int       `json:"used_tokens"`
	RemainingTokens int       `json:"remaining_tokens"`
	ResetsAt        time.Time `json:"resets_at"`
}

// AdminUser matches OpenAPI AdminUser schema.
type AdminUser struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name,omitempty"`
	Email       string     `json:"email,omitempty"`
	Department  *string    `json:"department"`
	Roles       []string   `json:"roles"`
	Status      string     `json:"status"`
	LastLoginAt *time.Time `json:"last_login_at"`
	SyncedAt    *time.Time `json:"synced_at"`
}

// AdminUserDetail matches OpenAPI AdminUserDetail schema.
type AdminUserDetail struct {
	AdminUser
	ActiveGrants   []AccessGrant `json:"active_grants"`
	OwnedDatasets  []string      `json:"owned_datasets"`
	RecentActivity []AuditLog    `json:"recent_activity"`
}

// SetUserRolesRequest matches PUT /v1/admin/users/{userId}/roles request body.
type SetUserRolesRequest struct {
	Roles  []string `json:"roles"`
	Reason string   `json:"reason,omitempty"`
}

// RoleInfo matches OpenAPI RoleInfo schema.
type RoleInfo struct {
	Name              string   `json:"name"`
	Label             string   `json:"label,omitempty"`
	MaxClassification string   `json:"max_classification,omitempty"`
	Permissions       []string `json:"permissions"`
	UserCount         int      `json:"user_count"`
}

// UserSyncResult matches OpenAPI UserSyncResult schema.
type UserSyncResult struct {
	Created    int       `json:"created"`
	Updated    int       `json:"updated"`
	Disabled   int       `json:"disabled"`
	Unchanged  int       `json:"unchanged"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
}

// AuditActor matches AuditLog.actor.
type AuditActor struct {
	ID       string `json:"id,omitempty"`
	Username string `json:"username,omitempty"`
}

// AuditLog matches OpenAPI AuditLog schema.
type AuditLog struct {
	ID           string         `json:"id"`
	OccurredAt   time.Time      `json:"occurred_at"`
	Actor        AuditActor     `json:"actor"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   *string        `json:"resource_id"`
	Result       string         `json:"result"`
	IP           string         `json:"ip,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
}

// SettingsUpdate matches OpenAPI SettingsUpdate schema.
type SettingsUpdate struct {
	ChatRetentionDays    int  `json:"chatRetentionDays"`
	AIDailyTokenQuota    int  `json:"aiDailyTokenQuota"`
	PreviewRowLimit      int  `json:"previewRowLimit"`
	GuestTokenTTLSeconds int  `json:"guestTokenTtlSeconds"`
	MaintenanceMode      bool `json:"maintenanceMode"`
}

// Settings matches OpenAPI Settings schema.
type Settings struct {
	SettingsUpdate
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
}

// FieldError represents one validation failure in Problem.errors[].
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// Problem matches RFC 9457 Problem Details (+ request_id, errors).
type Problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}
