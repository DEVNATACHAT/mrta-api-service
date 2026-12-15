package adapters

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"mrta/api-service/internal/models"
)

// ErrCircuitOpen is returned when a downstream adapter's circuit breaker is open.
var ErrCircuitOpen = errors.New("circuit breaker open")

// CatalogSearchQuery defines filter/pagination parameters for OpenMetadata/demo catalog search.
type CatalogSearchQuery struct {
	Q              string
	Category       string
	Classification string
	Owner          string
}

// CatalogRecord is the rich internal dataset representation returned by Catalog adapters.
type CatalogRecord struct {
	Detail   models.DatasetDetail
	CSVPath  string
	Source   string // "synthetic" | "real"
	OwnerOrg string
}

// Catalog adapter abstracts OpenMetadata (or demo-data/catalog.json).
type Catalog interface {
	Search(ctx context.Context, q CatalogSearchQuery) ([]CatalogRecord, error)
	Get(ctx context.Context, id string) (*CatalogRecord, error)
	Lineage(ctx context.Context, id string, depth int) (*models.Lineage, error)
	Health(ctx context.Context) string
}

// RowWriter receives rows sequentially during streaming download.
type RowWriter func(row []any) error

// Query adapter abstracts Trino read-only preview & streaming queries (or demo CSV reader).
type Query interface {
	Preview(ctx context.Context, rec *CatalogRecord, cols []string, limit int) ([][]any, bool, error)
	Stream(ctx context.Context, rec *CatalogRecord, cols []string, w RowWriter) error
	Health(ctx context.Context) string
}

// RLSClause represents a server-computed Row-Level Security filter for Superset guest tokens.
type RLSClause struct {
	Clause string `json:"clause"`
}

// BI adapter abstracts Apache Superset (or demo BI).
type BI interface {
	List(ctx context.Context, q string) ([]models.Dashboard, error)
	Get(ctx context.Context, id string) (*models.Dashboard, error)
	GuestToken(ctx context.Context, dash *models.Dashboard, principal models.Principal, rls []RLSClause, ttl time.Duration) (*models.GuestToken, error)
	Health(ctx context.Context) string
}

// IdPUser is a user fetched from Keycloak Admin API.
type IdPUser struct {
	ID          string
	Username    string
	DisplayName string
	Email       string
	Department  string
	OrgCode     string
	Roles       []string
	Active      bool
}

// IdP adapter abstracts Keycloak Admin API.
type IdP interface {
	ListUsers(ctx context.Context) ([]IdPUser, error)
	SetRoles(ctx context.Context, userID string, roles []string) error
	Health(ctx context.Context) string
}

// ChatMessage is a single role/content pair sent to the LLM.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest configures a streaming LLM chat call.
type ChatRequest struct {
	Model    string
	Messages []ChatMessage
	// Sources are passed for demo LLM grounding when running offline without Ollama.
	Sources []VectorHit
}

// LLM adapter abstracts Ollama / Ollama Cloud chat streaming and on-prem embedding.
type LLM interface {
	ModelName() string
	Embed(ctx context.Context, text string) ([]float32, error)
	ChatStream(ctx context.Context, req ChatRequest, onToken func(string) error) (models.AiUsageStats, error)
	Health(ctx context.Context) string
}

// VectorFilter enforces permission-aware vector search (C4 + C5: secret is ALWAYS excluded).
type VectorFilter struct {
	AllowedClassifications []string
	GrantedDatasetIDs      []string
	FilterDatasetIDs       []string
	OnlySynthetic          bool // true when LLM_EXTERNAL=true
	Principal              models.Principal
}

// VectorHit is a retrieved knowledge chunk from Qdrant or demo RAG index.
type VectorHit struct {
	DocID          string
	DatasetID      string
	Title          string
	Classification string
	ChunkType      string // "fact_sheet" | "document"
	Source         string // "synthetic" | "real"
	Content        string
	Snippet        string
	Score          float64
	OwnerOrg       string
}

// Vector adapter abstracts Qdrant (or demo in-memory knowledge index).
type Vector interface {
	Search(ctx context.Context, queryText string, vec []float32, filter VectorFilter, k int) ([]VectorHit, error)
	Health(ctx context.Context) string
}

// Storage adapter abstracts MinIO / S3-compatible object storage for dataset distributions.
type Storage interface {
	GetObject(ctx context.Context, objectKey string) (io.ReadCloser, error)
	PutObject(ctx context.Context, objectKey string, r io.Reader, size int64, contentType string) error
	Health(ctx context.Context) string
}

// RateLimiter abstracts Redis rate limiting, daily AI quota tracking, and grant cache invalidation.
type RateLimiter interface {
	AllowRequest(ctx context.Context, userID string, limitPerMin int) (allowed bool, retryAfterSec int, err error)
	CheckAndReserveAIQuestion(ctx context.Context, userID string, maxPerDay int) (allowed bool, retryAfterSec int, err error)
	RefundAIQuestion(ctx context.Context, userID string)
	GetAITokensUsedToday(ctx context.Context, userID string) (int, error)
	AddAITokensUsedToday(ctx context.Context, userID string, tokens int) error
	GetIdempotency(ctx context.Context, scope, key string) (bodyHash string, statusCode int, body []byte, ok bool)
	SetIdempotency(ctx context.Context, scope, key, bodyHash string, statusCode int, body []byte, ttl time.Duration)
	InvalidateGrantCache(ctx context.Context, userID, datasetID string)
	Health(ctx context.Context) string
}

// CircuitBreaker opens after threshold failures within window and resets after cooldown (design §9: 5 errors in 30s).
type CircuitBreaker struct {
	mu        sync.Mutex
	threshold int
	window    time.Duration
	cooldown  time.Duration
	failures  []time.Time
	openUntil time.Time
}

func NewCircuitBreaker(threshold int, window, cooldown time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		threshold: threshold,
		window:    window,
		cooldown:  cooldown,
	}
}

func (cb *CircuitBreaker) Allow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := time.Now()
	if now.Before(cb.openUntil) {
		return false
	}
	return true
}

func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = nil
	cb.openUntil = time.Time{}
}

func (cb *CircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-cb.window)
	kept := cb.failures[:0]
	for _, ts := range cb.failures {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	cb.failures = kept
	if len(cb.failures) >= cb.threshold {
		cb.openUntil = now.Add(cb.cooldown)
		cb.failures = nil
	}
}
