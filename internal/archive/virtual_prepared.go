package archive

import (
	"context"
	"database/sql"
)

// 只复用固定SQL，不复用结果，不改变原事务及业务检查。
// 仅在虚拟计划批次和完整核查的当前事务内持有有限语句。
type virtualPlanReader interface {
	metadataReader
	metadataQuerier
}

// 同一次快照准备内的固定SQL集合；只持有语句，不持有查询结果或额外数据库连接。
// 学习发生在原事务中，Prepare 只在事务结束后进行，避免单连接池死锁。
type virtualPreparedSet struct {
	db      *sql.DB
	stmts   map[string]*sql.Stmt
	pending map[string]bool
}

func newVirtualPreparedSet(db *sql.DB) *virtualPreparedSet {
	return &virtualPreparedSet{db: db, stmts: make(map[string]*sql.Stmt), pending: make(map[string]bool)}
}

func (s *virtualPreparedSet) warm(ctx context.Context) error {
	for query := range s.pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		stmt, err := s.db.PrepareContext(ctx, query)
		if err == nil {
			s.stmts[query] = stmt
		}
		delete(s.pending, query)
	}
	return ctx.Err()
}

func (s *virtualPreparedSet) close() {
	for _, stmt := range s.stmts {
		_ = stmt.Close()
	}
}

type virtualPreparedReader struct {
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
	set   *virtualPreparedSet
}

func newVirtualPreparedReader(tx *sql.Tx, sets ...*virtualPreparedSet) *virtualPreparedReader {
	r := &virtualPreparedReader{tx: tx, stmts: make(map[string]*sql.Stmt)}
	if len(sets) != 0 {
		r.set = sets[0]
	}
	return r
}

func (r *virtualPreparedReader) statement(ctx context.Context, query string) *sql.Stmt {
	if stmt := r.stmts[query]; stmt != nil {
		return stmt
	}
	if len(r.stmts) >= 64 {
		return nil
	}
	if r.set != nil {
		if parent := r.set.stmts[query]; parent != nil {
			stmt := r.tx.StmtContext(ctx, parent)
			r.stmts[query] = stmt
			return stmt
		}
		if len(r.set.stmts)+len(r.set.pending) < 64 {
			r.set.pending[query] = true
		}
	}
	stmt, err := r.tx.PrepareContext(ctx, query)
	if err != nil {
		// 原接口直接执行同一语句，正常返回原SQL/上下文错误。
		return nil
	}
	r.stmts[query] = stmt
	return stmt
}

func (r *virtualPreparedReader) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if stmt := r.statement(ctx, query); stmt != nil {
		return stmt.QueryRowContext(ctx, args...)
	}
	return r.tx.QueryRowContext(ctx, query, args...)
}

func (r *virtualPreparedReader) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if stmt := r.statement(ctx, query); stmt != nil {
		return stmt.QueryContext(ctx, args...)
	}
	return r.tx.QueryContext(ctx, query, args...)
}

func (r *virtualPreparedReader) close() {
	for _, stmt := range r.stmts {
		_ = stmt.Close()
	}
}
