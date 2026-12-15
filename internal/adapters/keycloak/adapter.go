package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
)

// Adapter connects to Keycloak Admin REST API using client_credentials.
type Adapter struct {
	baseURL      string
	realm        string
	clientID     string
	clientSecret string
	httpClient   *http.Client
	cb           *adapters.CircuitBreaker
}

func NewAdapter(baseURL, realm, clientID, clientSecret string) *Adapter {
	return &Adapter{
		baseURL:      strings.TrimRight(baseURL, "/"),
		realm:        realm,
		clientID:     clientID,
		clientSecret: clientSecret,
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		cb:           adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.baseURL == "" {
		return "degraded"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/realms/%s/.well-known/openid-configuration", a.baseURL, a.realm), nil)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "down"
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "ok"
	}
	return "degraded"
}

func (a *Adapter) token(ctx context.Context) (string, error) {
	if !a.cb.Allow() {
		return "", adapters.ErrCircuitOpen
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {a.clientID},
		"client_secret": {a.clientSecret},
	}
	endpoint := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", a.baseURL, a.realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return "", fmt.Errorf("keycloak token status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		a.cb.RecordFailure()
		return "", err
	}
	a.cb.RecordSuccess()
	return out.AccessToken, nil
}

func (a *Adapter) ListUsers(ctx context.Context) ([]adapters.IdPUser, error) {
	tok, err := a.token(ctx)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/admin/realms/%s/users?max=5000", a.baseURL, a.realm)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return nil, fmt.Errorf("keycloak users status %d", resp.StatusCode)
	}

	var kcUsers []struct {
		ID         string              `json:"id"`
		Username   string              `json:"username"`
		FirstName  string              `json:"firstName"`
		LastName   string              `json:"lastName"`
		Email      string              `json:"email"`
		Enabled    bool                `json:"enabled"`
		Attributes map[string][]string `json:"attributes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&kcUsers); err != nil {
		return nil, err
	}

	out := make([]adapters.IdPUser, 0, len(kcUsers))
	for _, ku := range kcUsers {
		display := strings.TrimSpace(ku.FirstName + " " + ku.LastName)
		if display == "" {
			display = ku.Username
		}
		dept := firstAttr(ku.Attributes, "department")
		orgCode := firstAttr(ku.Attributes, "org_code")
		if orgCode == "" {
			orgCode = dept
		}
		roles, _ := a.getUserRealmRoles(ctx, tok, ku.ID)
		out = append(out, adapters.IdPUser{
			ID:          ku.ID,
			Username:    ku.Username,
			DisplayName: display,
			Email:       ku.Email,
			Department:  dept,
			OrgCode:     orgCode,
			Roles:       roles,
			Active:      ku.Enabled,
		})
	}
	a.cb.RecordSuccess()
	return out, nil
}

func (a *Adapter) getUserRealmRoles(ctx context.Context, tok, userID string) ([]string, error) {
	endpoint := fmt.Sprintf("%s/admin/realms/%s/users/%s/role-mappings/realm", a.baseURL, a.realm, url.PathEscape(userID))
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var kcRoles []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&kcRoles); err != nil {
		return nil, err
	}
	var out []string
	for _, r := range kcRoles {
		out = append(out, r.Name)
	}
	return out, nil
}

func (a *Adapter) SetRoles(ctx context.Context, userID string, roles []string) error {
	tok, err := a.token(ctx)
	if err != nil {
		return err
	}
	// Resolve realm role representations first.
	type roleRep struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var targetReps []roleRep
	for _, rn := range roles {
		ep := fmt.Sprintf("%s/admin/realms/%s/roles/%s", a.baseURL, a.realm, url.PathEscape(rn))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := a.httpClient.Do(req)
		if err != nil {
			a.cb.RecordFailure()
			return err
		}
		var rep roleRep
		_ = json.NewDecoder(resp.Body).Decode(&rep)
		_ = resp.Body.Close()
		if rep.ID != "" {
			targetReps = append(targetReps, rep)
		}
	}

	ep := fmt.Sprintf("%s/admin/realms/%s/users/%s/role-mappings/realm", a.baseURL, a.realm, url.PathEscape(userID))
	body, _ := json.Marshal(targetReps)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return fmt.Errorf("keycloak set roles status %d", resp.StatusCode)
	}
	a.cb.RecordSuccess()
	return nil
}

func firstAttr(attrs map[string][]string, key string) string {
	if v, ok := attrs[key]; ok && len(v) > 0 {
		return v[0]
	}
	return ""
}
