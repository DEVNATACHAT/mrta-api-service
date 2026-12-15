package policy

import (
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// Action defines dataset-level actions governed by Authoritative AuthZ.
type Action string

const (
	ActionViewMeta  Action = "view_meta"
	ActionPreview   Action = "preview"
	ActionDownload  Action = "download"
	ActionAIContext Action = "ai_context"
)

// DatasetMeta carries minimal metadata required for authorization checks.
type DatasetMeta struct {
	ID             string
	Classification string
	OwnerOrg       string
	OwnerUserID    string
}

// GrantLookup checks whether a user currently holds an active non-expired grant for a dataset & action.
type GrantLookup interface {
	HasActiveGrant(userID, datasetID string, action Action) bool
}

// GrantLookupFunc adapts a plain function to GrantLookup.
type GrantLookupFunc func(userID, datasetID string, action Action) bool

func (f GrantLookupFunc) HasActiveGrant(userID, datasetID string, action Action) bool {
	if f == nil {
		return false
	}
	return f(userID, datasetID, action)
}

// IsOwner returns true if principal is data_owner of the dataset's owning department/user.
func IsOwner(p models.Principal, d DatasetMeta) bool {
	if !p.HasRole(constants.RoleDataOwner) {
		return false
	}
	if d.OwnerUserID != "" && d.OwnerUserID == p.Sub {
		return true
	}
	if d.OwnerOrg != "" && (d.OwnerOrg == p.OrgCode || d.OwnerOrg == p.Department) {
		return true
	}
	return false
}

// Allow is the single authoritative authorization check across catalog, preview, download, and AI RAG.
func Allow(p models.Principal, d DatasetMeta, a Action, g GrantLookup) bool {
	rank := constants.ClassificationRank(d.Classification)
	isAdmin := p.HasRole(constants.RoleAdmin)
	isOwner := IsOwner(p, d)

	// C5 Hard Rule: secret datasets NEVER enter AI/RAG under any role (even admin).
	if a == ActionAIContext && rank >= constants.ClassificationRank(constants.ClassSecret) {
		return false
	}

	// Metadata visibility: secret is visible only to admin, owner, or active grant holder.
	if a == ActionViewMeta {
		if rank < constants.ClassificationRank(constants.ClassSecret) {
			return true
		}
		if isAdmin || isOwner {
			return true
		}
		return g != nil && g.HasActiveGrant(p.Sub, d.ID, ActionPreview)
	}

	// Admin can preview/download non-secret (and secret metadata/data per admin role), but never AI secret.
	if isAdmin {
		return true
	}

	// Data owner owns their department's datasets.
	if isOwner {
		return true
	}

	// Download requires at least analyst/data_owner/admin OR explicit download grant (public allows download per spec).
	if a == ActionDownload {
		if rank == constants.ClassificationRank(constants.ClassPublic) {
			return p.HasAnyRole(constants.RoleViewer, constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin)
		}
		if g != nil && g.HasActiveGrant(p.Sub, d.ID, ActionDownload) {
			return true
		}
		if rank == constants.ClassificationRank(constants.ClassInternal) {
			return p.HasAnyRole(constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin)
		}
		return false
	}

	switch d.Classification {
	case constants.ClassPublic:
		return p.HasAnyRole(constants.RoleViewer, constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin)
	case constants.ClassInternal:
		return p.HasAnyRole(constants.RoleViewer, constants.RoleAnalyst, constants.RoleDataOwner, constants.RoleAdmin)
	case constants.ClassConfidential:
		return g != nil && g.HasActiveGrant(p.Sub, d.ID, a)
	default: // secret
		if a == ActionAIContext {
			return false
		}
		return g != nil && g.HasActiveGrant(p.Sub, d.ID, a)
	}
}

// MaxClassificationForRoles returns the highest default classification accessible without a grant.
func MaxClassificationForRoles(roles []string) string {
	p := models.Principal{Roles: roles}
	if p.HasRole(constants.RoleAdmin) {
		return constants.ClassConfidential
	}
	if p.HasRole(constants.RoleDataOwner) || p.HasRole(constants.RoleAnalyst) || p.HasRole(constants.RoleViewer) {
		return constants.ClassInternal
	}
	return constants.ClassPublic
}

// ResolveMyAccess computes DatasetDetail.my_access for the caller.
func ResolveMyAccess(p models.Principal, d DatasetMeta, activeGrant *models.AccessGrant, pendingReq *models.AccessRequest) models.MyAccessDetail {
	gl := GrantLookupFunc(func(userID, datasetID string, action Action) bool {
		if activeGrant == nil || activeGrant.Status != "active" {
			return false
		}
		if activeGrant.DatasetID != datasetID || activeGrant.User.ID != userID {
			return false
		}
		if action == ActionDownload {
			return activeGrant.AccessLevel == "download"
		}
		return activeGrant.AccessLevel == "preview" || activeGrant.AccessLevel == "download"
	})

	canPreview := Allow(p, d, ActionPreview, gl)
	canDownload := Allow(p, d, ActionDownload, gl)

	detail := models.MyAccessDetail{
		CanPreview:  canPreview,
		CanDownload: canDownload,
	}

	if p.HasRole(constants.RoleAdmin) || IsOwner(p, d) {
		detail.Level = "owner"
		return detail
	}
	if activeGrant != nil && activeGrant.Status == "active" {
		id := activeGrant.ID
		exp := activeGrant.ExpiresAt
		detail.Level = "granted"
		detail.GrantID = &id
		detail.ExpiresAt = &exp
		return detail
	}
	if pendingReq != nil && pendingReq.Status == "pending" {
		id := pendingReq.ID
		detail.Level = "pending"
		detail.PendingRequestID = &id
		return detail
	}
	if canPreview {
		detail.Level = "open"
		return detail
	}
	if d.Classification == constants.ClassSecret {
		detail.Level = "none"
		return detail
	}
	detail.Level = "requestable"
	return detail
}
