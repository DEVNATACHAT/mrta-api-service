package demo

import (
	"context"
	"sync"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/repositories"
)

// IdPAdapter simulates Keycloak Admin API in demo mode.
type IdPAdapter struct {
	mu    sync.Mutex
	users []adapters.IdPUser
}

func NewIdPAdapter() *IdPAdapter {
	return &IdPAdapter{
		users: []adapters.IdPUser{
			{
				ID: repositories.DemoAdminID, Username: "admin1", DisplayName: "ศิริพร แสงทอง",
				Email: "siriporn.s@mrta.go.th", Department: "ฝทส.", OrgCode: "ฝทส.",
				Roles: []string{constants.RoleAdmin, constants.RoleDataOwner, constants.RoleAnalyst}, Active: true,
			},
			{
				ID: repositories.DemoOwnerID, Username: "owner1", DisplayName: "ประเสริฐ อินทร์แก้ว",
				Email: "prasert.i@mrta.go.th", Department: "ฝปก.", OrgCode: "ฝปก.",
				Roles: []string{constants.RoleDataOwner, constants.RoleAnalyst}, Active: true,
			},
			{
				ID: repositories.DemoHROwnerID, Username: "malee.t", DisplayName: "มาลี ทองดี",
				Email: "malee.t@mrta.go.th", Department: "ฝทบ.", OrgCode: "ฝทบ.",
				Roles: []string{constants.RoleDataOwner}, Active: true,
			},
			{
				ID: repositories.DemoAnalystID, Username: "analyst1", DisplayName: "นที สมใจ",
				Email: "natee.s@mrta.go.th", Department: "ฝทส.", OrgCode: "ฝทส.",
				Roles: []string{constants.RoleAnalyst}, Active: true,
			},
			{
				ID: repositories.DemoViewerID, Username: "viewer1", DisplayName: "ธนกร วงศ์ใหญ่",
				Email: "thanakorn.w@mrta.go.th", Department: "ฝรด.", OrgCode: "ฝรด.",
				Roles: []string{constants.RoleViewer}, Active: true,
			},
		},
	}
}

func (i *IdPAdapter) Health(ctx context.Context) string { return "ok" }

func (i *IdPAdapter) ListUsers(ctx context.Context) ([]adapters.IdPUser, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	cp := make([]adapters.IdPUser, len(i.users))
	copy(cp, i.users)
	return cp, nil
}

func (i *IdPAdapter) SetRoles(ctx context.Context, userID string, roles []string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	for idx := range i.users {
		if i.users[idx].ID == userID {
			cp := make([]string, len(roles))
			copy(cp, roles)
			i.users[idx].Roles = cp
			return nil
		}
	}
	return nil
}
