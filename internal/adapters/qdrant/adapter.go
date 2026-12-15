package qdrant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
)

// Adapter searches Qdrant with mandatory permission + anti-secret filters (C4 & C5).
type Adapter struct {
	baseURL    string
	collection string
	httpClient *http.Client
	cb         *adapters.CircuitBreaker
}

func NewAdapter(baseURL, collection string) *Adapter {
	return &Adapter{
		baseURL:    strings.TrimRight(baseURL, "/"),
		collection: collection,
		httpClient: &http.Client{Timeout: 3 * time.Second},
		cb:         adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.baseURL == "" {
		return "degraded"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/collections", nil)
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

func (a *Adapter) Search(ctx context.Context, queryText string, vec []float32, filter adapters.VectorFilter, k int) ([]adapters.VectorHit, error) {
	if !a.cb.Allow() {
		return nil, adapters.ErrCircuitOpen
	}
	if k <= 0 {
		k = 8
	}

	// Build Qdrant permission filter: ALWAYS exclude classification=secret (C5).
	allowedClasses := make([]string, 0, len(filter.AllowedClassifications))
	for _, c := range filter.AllowedClassifications {
		if c != constants.ClassSecret {
			allowedClasses = append(allowedClasses, c)
		}
	}

	mustNot := []map[string]any{
		{"key": "classification", "match": map[string]any{"value": constants.ClassSecret}},
	}
	should := []map[string]any{}
	if len(allowedClasses) > 0 {
		should = append(should, map[string]any{
			"key": "classification", "match": map[string]any{"any": allowedClasses},
		})
	}
	if len(filter.GrantedDatasetIDs) > 0 {
		should = append(should, map[string]any{
			"key": "dataset_id", "match": map[string]any{"any": filter.GrantedDatasetIDs},
		})
	}
	must := []map[string]any{}
	if filter.OnlySynthetic {
		must = append(must, map[string]any{
			"key": "source", "match": map[string]any{"value": "synthetic"},
		})
	}
	if len(filter.FilterDatasetIDs) > 0 {
		must = append(must, map[string]any{
			"key": "dataset_id", "match": map[string]any{"any": filter.FilterDatasetIDs},
		})
	}

	qFilter := map[string]any{
		"must_not": mustNot,
	}
	if len(must) > 0 {
		qFilter["must"] = must
	}
	if len(should) > 0 {
		qFilter["should"] = should
	}

	body, _ := json.Marshal(map[string]any{
		"vector":       vec,
		"limit":        k,
		"with_payload": true,
		"filter":       qFilter,
	})

	ep := fmt.Sprintf("%s/collections/%s/points/search", a.baseURL, a.collection)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return nil, fmt.Errorf("qdrant search status %d", resp.StatusCode)
	}

	var raw struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	a.cb.RecordSuccess()

	out := make([]adapters.VectorHit, 0, len(raw.Result))
	for _, r := range raw.Result {
		cls := strField(r.Payload, "classification")
		if cls == constants.ClassSecret {
			continue // C5 extra guard
		}
		out = append(out, adapters.VectorHit{
			DocID:          strField(r.Payload, "doc_id"),
			DatasetID:      strField(r.Payload, "dataset_id"),
			Title:          strField(r.Payload, "title"),
			Classification: cls,
			ChunkType:      strField(r.Payload, "chunk_type"),
			Source:         strField(r.Payload, "source"),
			Content:        strField(r.Payload, "content"),
			Snippet:        strField(r.Payload, "snippet"),
			OwnerOrg:       strField(r.Payload, "owner_org"),
			Score:          r.Score,
		})
	}
	return out, nil
}

func strField(m map[string]any, key string) string {
	if v, ok := m[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}
