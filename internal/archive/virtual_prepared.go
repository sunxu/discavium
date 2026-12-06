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

type virtualPreparedReader struct {
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
}

func newVirtualPreparedReader(tx *sql.Tx) *virtualPreparedReader {
	return &virtualPreparedReader{tx: tx, stmts: make(map[string]*sql.Stmt)}
}

func (r *virtualPreparedReader) statement(ctx context.Context, query string) *sql.Stmt {
	if stmt := r.stmts[query]; stmt != nil {
		return stmt
	}
	if len(r.stmts) >= 64 {
		return nil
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
