package openmetadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// Adapter connects to OpenMetadata v1 REST API with 5s timeout, 2 GET retries, and circuit breaker.
type Adapter struct {
	baseURL    string
	token      string
	httpClient *http.Client
	cb         *adapters.CircuitBreaker
}

func NewAdapter(baseURL, token string) *Adapter {
	return &Adapter{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      token,
		httpClient: &http.Client{Timeout: 5 * time.Second},
		cb:         adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.baseURL == "" {
		return "degraded"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/api/v1/system/version", nil)
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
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

func (a *Adapter) doGet(ctx context.Context, endpoint string, dst any) error {
	if !a.cb.Allow() {
		return adapters.ErrCircuitOpen
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		if a.token != "" {
			req.Header.Set("Authorization", "Bearer "+a.token)
		}
		resp, err := a.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			_ = resp.Body.Close()
			a.cb.RecordSuccess()
			return nil
		}
		if resp.StatusCode >= 500 {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("openmetadata status %d", resp.StatusCode)
			continue
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
			return err
		}
		a.cb.RecordSuccess()
		return nil
	}
	a.cb.RecordFailure()
	return lastErr
}

type omTable struct {
	FullyQualifiedName string `json:"fullyQualifiedName"`
	Name               string `json:"name"`
	DisplayName        string `json:"displayName"`
	Description        string `json:"description"`
	Version            float64 `json:"version"`
	UpdatedAt          int64  `json:"updatedAt"`
	Owner              *struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	} `json:"owner"`
	Tags []struct {
		TagFQN string `json:"tagFQN"`
	} `json:"tags"`
	Columns []struct {
		Name        string `json:"name"`
		DataType    string `json:"dataType"`
		Description string `json:"description"`
		Constraint  string `json:"constraint"`
		Tags        []struct {
			TagFQN string `json:"tagFQN"`
		} `json:"tags"`
	} `json:"columns"`
}

func (a *Adapter) Search(ctx context.Context, q adapters.CatalogSearchQuery) ([]adapters.CatalogRecord, error) {
	query := q.Q
	if query == "" {
		query = "*"
	}
	ep := fmt.Sprintf("%s/api/v1/search/query?q=%s&index=table_search_index&size=100", a.baseURL, url.QueryEscape(query))
	var resp struct {
		Hits struct {
			Hits []struct {
				Source omTable `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := a.doGet(ctx, ep, &resp); err != nil {
		return nil, err
	}
	var out []adapters.CatalogRecord
	for _, h := range resp.Hits.Hits {
		rec := toCatalogRecord(h.Source)
		if q.Category != "" && rec.Detail.Category != q.Category {
			continue
		}
		if q.Classification != "" && rec.Detail.Classification != q.Classification {
			continue
		}
		if q.Owner != "" && rec.Detail.Owner.Department != q.Owner {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (a *Adapter) Get(ctx context.Context, id string) (*adapters.CatalogRecord, error) {
	ep := fmt.Sprintf("%s/api/v1/tables/name/%s?fields=columns,tags,owner", a.baseURL, url.PathEscape(id))
	var tbl omTable
	if err := a.doGet(ctx, ep, &tbl); err != nil {
		return nil, err
	}
	if tbl.Name == "" && tbl.FullyQualifiedName == "" {
		return nil, nil
	}
	rec := toCatalogRecord(tbl)
	return &rec, nil
}

func (a *Adapter) Lineage(ctx context.Context, id string, depth int) (*models.Lineage, error) {
	ep := fmt.Sprintf("%s/api/v1/lineage/table/name/%s?upstreamDepth=%d&downstreamDepth=%d", a.baseURL, url.PathEscape(id), depth, depth)
	var raw struct {
		Nodes []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
			Type        string `json:"type"`
		} `json:"nodes"`
		UpstreamEdges   []struct{ FromEntity, ToEntity string } `json:"upstreamEdges"`
		DownstreamEdges []struct{ FromEntity, ToEntity string } `json:"downstreamEdges"`
	}
	if err := a.doGet(ctx, ep, &raw); err != nil {
		return nil, err
	}
	lin := &models.Lineage{DatasetID: id}
	for _, n := range raw.Nodes {
		title := n.DisplayName
		if title == "" {
			title = n.Name
		}
		nodeType := "table"
		if strings.Contains(strings.ToLower(n.Type), "dashboard") {
			nodeType = "dashboard"
		} else if strings.Contains(strings.ToLower(n.Type), "pipeline") {
			nodeType = "pipeline"
		}
		t := title
		lin.Nodes = append(lin.Nodes, models.LineageNode{
			ID:         n.ID,
			Title:      &t,
			Type:       nodeType,
			Restricted: false,
		})
	}
	for _, e := range append(raw.UpstreamEdges, raw.DownstreamEdges...) {
		lin.Edges = append(lin.Edges, models.LineageEdge{From: e.FromEntity, To: e.ToEntity})
	}
	return lin, nil
}

func toCatalogRecord(t omTable) adapters.CatalogRecord {
	classification := constants.ClassInternal
	var tags []string
	for _, tg := range t.Tags {
		fqn := strings.ToLower(tg.TagFQN)
		tags = append(tags, tg.TagFQN)
		switch {
		case strings.Contains(fqn, "secret"):
			classification = constants.ClassSecret
		case strings.Contains(fqn, "confidential"):
			classification = constants.ClassConfidential
		case strings.Contains(fqn, "public"):
			classification = constants.ClassPublic
		case strings.Contains(fqn, "internal"):
			classification = constants.ClassInternal
		}
	}

	cols := make([]models.Column, 0, len(t.Columns))
	for _, c := range t.Columns {
		isPII := false
		for _, tg := range c.Tags {
			if strings.Contains(strings.ToLower(tg.TagFQN), "pii") {
				isPII = true
			}
		}
		cols = append(cols, models.Column{
			Name:         c.Name,
			DataType:     strings.ToLower(c.DataType),
			Description:  c.Description,
			Nullable:     c.Constraint != "NOT_NULL" && c.Constraint != "PRIMARY_KEY",
			IsPrimaryKey: c.Constraint == "PRIMARY_KEY",
			PII:          isPII,
		})
	}

	ownerDept := "ฝปก."
	ownerName := ""
	if t.Owner != nil {
		ownerDept = t.Owner.Name
		ownerName = t.Owner.DisplayName
	}
	id := t.FullyQualifiedName
	if id == "" {
		id = t.Name
	}
	title := t.DisplayName
	if title == "" {
		title = t.Name
	}
	updated := time.UnixMilli(t.UpdatedAt).UTC()
	if t.UpdatedAt == 0 {
		updated = time.Now().UTC()
	}

	return adapters.CatalogRecord{
		Detail: models.DatasetDetail{
			ID:             id,
			Title:          title,
			Description:    t.Description,
			Category:       strings.SplitN(id, ".", 2)[0],
			Classification: classification,
			Owner:          models.Owner{Department: ownerDept, Name: ownerName},
			Tags:           tags,
			TableFQN:       t.FullyQualifiedName,
			Version:        fmt.Sprintf("%.1f", t.Version),
			Columns:        cols,
			UpdatedAt:      updated,
		},
		Source:   "real",
		OwnerOrg: ownerDept,
	}
}
