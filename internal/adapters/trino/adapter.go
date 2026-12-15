package trino

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"time"

	_ "github.com/trinodb/trino-go-client/trino"

	"mrta/api-service/internal/adapters"
)

var safeIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Adapter executes strictly read-only, column-whitelisted queries against Trino.
type Adapter struct {
	dsn     string
	catalog string
	schema  string
	db      *sql.DB
	cb      *adapters.CircuitBreaker
}

func NewAdapter(dsn, catalog, schema string) (*Adapter, error) {
	if dsn == "" {
		return &Adapter{
			catalog: catalog,
			schema:  schema,
			cb:      adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
		}, nil
	}
	db, err := sql.Open("trino", dsn)
	if err != nil {
		return nil, err
	}
	return &Adapter{
		dsn:     dsn,
		catalog: catalog,
		schema:  schema,
		db:      db,
		cb:      adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}, nil
}

func (a *Adapter) Health(ctx context.Context) string {
	if a.db == nil {
		return "degraded"
	}
	pCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := a.db.PingContext(pCtx); err != nil {
		return "down"
	}
	return "ok"
}

func (a *Adapter) buildSelectSQL(rec *adapters.CatalogRecord, cols []string, limit int) (string, error) {
	if len(cols) == 0 {
		return "", fmt.Errorf("no columns selected")
	}
	// Whitelist every column identifier against dataset metadata + strict regex (no raw user SQL).
	allowed := map[string]bool{}
	for _, c := range rec.Detail.Columns {
		allowed[c.Name] = true
	}
	quotedCols := make([]string, 0, len(cols))
	for _, col := range cols {
		if !allowed[col] || !safeIdent.MatchString(col) {
			return "", fmt.Errorf("disallowed column identifier: %q", col)
		}
		quotedCols = append(quotedCols, `"`+col+`"`)
	}

	tableParts := strings.Split(rec.Detail.TableFQN, ".")
	if len(tableParts) == 0 || rec.Detail.TableFQN == "" {
		tableParts = []string{a.catalog, a.schema, strings.ReplaceAll(rec.Detail.ID, ".", "_")}
	}
	quotedTable := make([]string, 0, len(tableParts))
	for _, p := range tableParts {
		if !safeIdent.MatchString(p) {
			return "", fmt.Errorf("invalid table identifier segment: %q", p)
		}
		quotedTable = append(quotedTable, `"`+p+`"`)
	}

	q := fmt.Sprintf("SELECT %s FROM %s", strings.Join(quotedCols, ", "), strings.Join(quotedTable, "."))
	if limit > 0 {
		if limit > 100 {
			limit = 100
		}
		q += fmt.Sprintf(" LIMIT %d", limit)
	}
	return q, nil
}

func (a *Adapter) Preview(ctx context.Context, rec *adapters.CatalogRecord, cols []string, limit int) ([][]any, bool, error) {
	if a.db == nil {
		return nil, false, adapters.ErrCircuitOpen
	}
	if !a.cb.Allow() {
		return nil, false, adapters.ErrCircuitOpen
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	// Request limit+1 to know whether results are truncated.
	sqlStr, err := a.buildSelectSQL(rec, cols, limit)
	if err != nil {
		return nil, false, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rows, err := a.db.QueryContext(qCtx, sqlStr)
	if err != nil {
		a.cb.RecordFailure()
		return nil, false, err
	}
	defer rows.Close()

	var result [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, false, err
		}
		result = append(result, vals)
	}
	a.cb.RecordSuccess()
	return result, len(result) >= limit, rows.Err()
}

func (a *Adapter) Stream(ctx context.Context, rec *adapters.CatalogRecord, cols []string, w adapters.RowWriter) error {
	if a.db == nil || !a.cb.Allow() {
		return adapters.ErrCircuitOpen
	}
	sqlStr, err := a.buildSelectSQL(rec, cols, 0)
	if err != nil {
		return err
	}
	rows, err := a.db.QueryContext(ctx, sqlStr)
	if err != nil {
		a.cb.RecordFailure()
		return err
	}
	defer rows.Close()

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if err := w(vals); err != nil {
			return err
		}
	}
	a.cb.RecordSuccess()
	return rows.Err()
}
