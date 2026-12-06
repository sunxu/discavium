package archive

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// 语句复用不能跨事务复用结果、绕过回滚或保留失效事务。
func TestVirtualPreparedSetTransaction(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	check(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	_, err = db.ExecContext(ctx, "CREATE TABLE fixture(id INTEGER PRIMARY KEY, value TEXT)")
	check(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO fixture VALUES(1,'old'),(2,'other')")
	check(t, err)
	set := newVirtualPreparedSet(db)
	defer set.close()
	const q = "SELECT value FROM fixture WHERE id=?"
	read := func(r virtualPlanReader, id int, want string) {
		t.Helper()
		var value string
		check(t, r.QueryRowContext(ctx, q, id).Scan(&value))
		if value != want {
			t.Fatal("事务读取结果错误", id, value, want)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	check(t, err)
	r := newVirtualPreparedReader(tx, set)
	read(r, 1, "old")
	read(r, 2, "other")
	check(t, tx.Commit())
	r.close()
	check(t, set.warm(ctx))
	if len(set.stmts) != 1 || len(set.pending) != 0 {
		t.Fatal("未复用固定语句")
	}
	_, err = db.ExecContext(ctx, "UPDATE fixture SET value='new' WHERE id=1")
	check(t, err)
	tx, err = db.BeginTx(ctx, nil)
	check(t, err)
	r = newVirtualPreparedReader(tx, set)
	read(r, 1, "new")
	_, err = tx.ExecContext(ctx, "UPDATE fixture SET value='rollback' WHERE id=1")
	check(t, err)
	read(r, 1, "rollback")
	check(t, tx.Rollback())
	r.close()
	tx, err = db.BeginTx(ctx, nil)
	check(t, err)
	defer tx.Rollback()
	r = newVirtualPreparedReader(tx, set)
	defer r.close()
	read(r, 1, "new")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	var value string
	if err := r.QueryRowContext(cancelled, q, 1).Scan(&value); !errors.Is(err, context.Canceled) {
		t.Fatal("取消被绕过", err)
	}
	t.Log("VIRTUAL_PREPARED_TRANSACTION_PASS current_values=true rollback=true cancellation=true")
}
