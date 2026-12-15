package constants

// Roles (PROPOSAL C6 — Keycloak realm roles)
const (
	RoleViewer    = "viewer"
	RoleAnalyst   = "analyst"
	RoleDataOwner = "data_owner"
	RoleAdmin     = "admin"
)

// Classifications (PROPOSAL C1 — must match web-portal, api, data-platform)
const (
	ClassPublic       = "public"
	ClassInternal     = "internal"
	ClassConfidential = "confidential"
	ClassSecret       = "secret"
)

// ClassificationRank maps classification names to comparable integer ranks.
func ClassificationRank(c string) int {
	switch c {
	case ClassPublic:
		return 0
	case ClassInternal:
		return 1
	case ClassConfidential:
		return 2
	case ClassSecret:
		return 3
	default:
		return 3 // fail-closed
	}
}

// ValidClassification checks if a classification string is one of the 4 allowed levels.
func ValidClassification(c string) bool {
	switch c {
	case ClassPublic, ClassInternal, ClassConfidential, ClassSecret:
		return true
	default:
		return false
	}
}

// ValidRole checks if a role string is one of the 4 allowed roles.
func ValidRole(r string) bool {
	switch r {
	case RoleViewer, RoleAnalyst, RoleDataOwner, RoleAdmin:
		return true
	default:
		return false
	}
}

// Context keys
const (
	CtxRequestID = "request_id"
	CtxPrincipal = "principal"
	CtxLanguage  = "language"
)

// Headers
const (
	HeaderRequestID      = "X-Request-Id"
	HeaderAcceptLanguage = "Accept-Language"
	HeaderIdempotencyKey = "Idempotency-Key"
	HeaderMaskedColumns  = "X-Masked-Columns"
	HeaderRetryAfter     = "Retry-After"
	HeaderDemoRole       = "X-Demo-Role"
)

// Problem URI base (RFC 9457)
const ProblemTypeBase = "https://data-portal.mrta.internal/problems/"

const (
	ProblemUnauthorized          = ProblemTypeBase + "unauthorized"
	ProblemAccessDenied          = ProblemTypeBase + "access-denied"
	ProblemNotFound              = ProblemTypeBase + "not-found"
	ProblemValidation            = ProblemTypeBase + "validation"
	ProblemConflict              = ProblemTypeBase + "conflict"
	ProblemRateLimited           = ProblemTypeBase + "rate-limited"
	ProblemAIQuotaExceeded       = ProblemTypeBase + "ai-quota-exceeded"
	ProblemDependencyUnavailable = ProblemTypeBase + "dependency-unavailable"
	ProblemMaintenance           = ProblemTypeBase + "maintenance"
	ProblemQueryTimeout          = ProblemTypeBase + "query-timeout"
	ProblemInternal              = ProblemTypeBase + "internal-error"
)
