package search

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Whether a video lacks its search document can be too slow to learn on a large, busy home:
// the search then keeps to what it knew, never to reading every transcript's lines.
func TestBM25MissingNotKnownInTime(t *testing.T) {
	c := &bm25StateConn{}
	db := sql.OpenDB(c)
	defer db.Close()
	h := &Handler{DB: db}
	ctx := context.Background()

	// every search's check is late, the one no search waits for is not
	c.missing = true
	if ready, missing := h.bm25Now(ctx); !ready || missing {
		t.Fatalf("not known at first: ready %v missing %v, want ready and none missing", ready, missing)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, missing := h.bm25Now(ctx); missing {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a missing document is never found when each search's check is late")
		}
	}
	// and what was known stands while the indexes cannot be read
	c.down.Store(true)
	h.bm25.mu.Lock()
	h.bm25.at = time.Now().Add(-time.Hour)
	h.bm25.mu.Unlock()
	if ready, missing := h.bm25Now(ctx); ready || !missing {
		t.Fatalf("the indexes not read: ready %v missing %v", ready, missing)
	}
}

// bm25StateConn is late for a check with a search's deadline.
type bm25StateConn struct {
	missing bool
	down    atomic.Bool
}

func (c *bm25StateConn) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c *bm25StateConn) Driver() driver.Driver                        { return nil }
func (c *bm25StateConn) Close() error                                 { return nil }
func (c *bm25StateConn) Prepare(string) (driver.Stmt, error)          { return nil, driver.ErrSkip }
func (c *bm25StateConn) Begin() (driver.Tx, error)                    { return nil, driver.ErrSkip }

func (c *bm25StateConn) QueryContext(ctx context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(q, "video_search_docs d WHERE") {
		if end, ok := ctx.Deadline(); ok && time.Until(end) <= bm25StateProbe {
			return nil, context.DeadlineExceeded
		}
		return &bm25StateRows{v: c.missing}, nil
	}
	if strings.Contains(q, "pg_index") && !c.down.Load() {
		return &bm25StateRows{v: int64(2)}, nil
	}
	return nil, errors.New("unexpected query " + q)
}

type bm25StateRows struct {
	v    any
	done bool
}

func (r *bm25StateRows) Columns() []string { return []string{"v"} }
func (r *bm25StateRows) Close() error      { return nil }
func (r *bm25StateRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done, dest[0] = true, r.v
	return nil
}
