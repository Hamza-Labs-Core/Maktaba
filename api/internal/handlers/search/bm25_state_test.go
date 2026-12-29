package search

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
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

	c.slow = true
	if ready, missing := h.bm25Now(ctx); !ready || missing {
		t.Fatalf("not known at first: ready %v missing %v, want ready and none missing", ready, missing)
	}
	if h.bm25.ttl != bm25StateRetry {
		t.Fatalf("asked again after %v, want %v", h.bm25.ttl, bm25StateRetry)
	}
	c.slow, c.missing = false, true
	h.bm25.at = time.Now().Add(-time.Hour)
	if _, missing := h.bm25Now(ctx); !missing {
		t.Fatal("a missing document is not seen")
	}
	c.slow = true
	h.bm25.at = time.Now().Add(-time.Hour)
	if _, missing := h.bm25Now(ctx); !missing {
		t.Fatal("what was known before is lost when the probe is late")
	}
}

type bm25StateConn struct{ slow, missing bool }

func (c *bm25StateConn) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c *bm25StateConn) Driver() driver.Driver                        { return nil }
func (c *bm25StateConn) Close() error                                 { return nil }
func (c *bm25StateConn) Prepare(string) (driver.Stmt, error)          { return nil, driver.ErrSkip }
func (c *bm25StateConn) Begin() (driver.Tx, error)                    { return nil, driver.ErrSkip }

func (c *bm25StateConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(q, "video_search_docs d WHERE") {
		if c.slow {
			return nil, context.DeadlineExceeded
		}
		return &bm25StateRows{v: c.missing}, nil
	}
	if strings.Contains(q, "pg_index") {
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
