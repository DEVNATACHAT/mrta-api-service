package policy

import (
	"testing"

	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

func TestAllowMatrix(t *testing.T) {
	viewer := models.Principal{Sub: "u-viewer", Roles: []string{constants.RoleViewer}, OrgCode: "ฝรด."}
	analyst := models.Principal{Sub: "u-analyst", Roles: []string{constants.RoleAnalyst}, OrgCode: "ฝทส."}
	owner := models.Principal{Sub: "u-owner", Roles: []string{constants.RoleDataOwner}, OrgCode: "ฝทบ."}
	admin := models.Principal{Sub: "u-admin", Roles: []string{constants.RoleAdmin}, OrgCode: "ฝทส."}

	pubDS := DatasetMeta{ID: "ridership.blue_line_daily", Classification: constants.ClassPublic, OwnerOrg: "ฝปก."}
	intDS := DatasetMeta{ID: "revenue.blue_line_monthly", Classification: constants.ClassInternal, OwnerOrg: "ฝธด."}
	confDS := DatasetMeta{ID: "hr.employees", Classification: constants.ClassConfidential, OwnerOrg: "ฝทบ."}
	secDS := DatasetMeta{ID: "budget.draft_2570", Classification: constants.ClassSecret, OwnerOrg: "ฝทบ."}

	grantHRPreview := GrantLookupFunc(func(userID, datasetID string, action Action) bool {
		return userID == "u-analyst" && datasetID == "hr.employees" && action != ActionDownload
	})

	cases := []struct {
		name string
		p    models.Principal
		d    DatasetMeta
		a    Action
		g    GrantLookup
		want bool
	}{
		{"viewer preview public", viewer, pubDS, ActionPreview, nil, true},
		{"viewer preview internal", viewer, intDS, ActionPreview, nil, true},
		{"viewer download internal denied", viewer, intDS, ActionDownload, nil, false},
		{"analyst download internal allowed", analyst, intDS, ActionDownload, nil, true},
		{"analyst preview confidential no grant denied", analyst, confDS, ActionPreview, nil, false},
		{"analyst preview confidential with grant allowed", analyst, confDS, ActionPreview, grantHRPreview, true},
		{"analyst download confidential with preview-only grant denied", analyst, confDS, ActionDownload, grantHRPreview, false},
		{"owner preview confidential allowed", owner, confDS, ActionPreview, nil, true},
		{"owner download confidential allowed", owner, confDS, ActionDownload, nil, true},
		{"viewer view secret metadata denied", viewer, secDS, ActionViewMeta, nil, false},
		{"admin view secret metadata allowed", admin, secDS, ActionViewMeta, nil, true},
		{"C5: admin AI context secret MUST be denied", admin, secDS, ActionAIContext, nil, false},
		{"C5: owner AI context secret MUST be denied", owner, secDS, ActionAIContext, nil, false},
		{"C5: grant AI context secret MUST be denied", analyst, secDS, ActionAIContext, GrantLookupFunc(func(string, string, Action) bool { return true }), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Allow(tc.p, tc.d, tc.a, tc.g)
			if got != tc.want {
				t.Fatalf("Allow(%s, %s, %s) = %v; want %v", tc.p.Sub, tc.d.ID, tc.a, got, tc.want)
			}
		})
	}
}
