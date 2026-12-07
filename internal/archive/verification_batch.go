package archive

import (
	"context"
	"errors"
)

const (
	MaxVerificationBatchFiles = 32
	MaxVerificationBatchBytes = int64(4 << 30)
)

var (
	ErrInvalidVerificationBatch = errors.New("校验集合无效")
	ErrVerificationBusy         = errors.New("已有校验操作正在执行")
	ErrVerificationVersion      = errors.New("登记版本已变化")
	ErrVerificationBudget       = errors.New("本批读取预算不足")
)

type VerificationTarget struct {
	LocationID int64 `json:"location_id"`
	VersionID  int64 `json:"version_id"`
}

type VerificationItem struct {
	VerificationTarget
	State        string        `json:"state"`
	Verification *Verification `json:"verification,omitempty"`
}

type VerificationBatch struct {
	Items        []VerificationItem `json:"items"`
	BudgetBytes  int64              `json:"budget_bytes"`
	ChargedBytes int64              `json:"charged_bytes"`
}

// VerifyBatch 仅处理明确选定的固定版本，串行读取，不启动后台任务。
// 每项独立提交已完成的证据；取消或失败不撤销已有成功项。
func (s *Store) VerifyBatch(ctx context.Context, targets []VerificationTarget) (VerificationBatch, error) {
	var out VerificationBatch
	if len(targets) == 0 || len(targets) > MaxVerificationBatchFiles {
		return out, ErrInvalidVerificationBatch
	}
	seen := make(map[int64]bool, len(targets))
	for _, target := range targets {
		if target.LocationID <= 0 || target.VersionID <= 0 || seen[target.LocationID] {
			return out, ErrInvalidVerificationBatch
		}
		seen[target.LocationID] = true
	}
	if !s.verifyMu.TryLock() {
		return out, ErrVerificationBusy
	}
	defer s.verifyMu.Unlock()
	out.BudgetBytes = MaxVerificationBatchBytes
	remaining := out.BudgetBytes
	for _, target := range targets {
		item := VerificationItem{VerificationTarget: target, State: "not_attempted"}
		if ctx.Err() == nil {
			v, err := s.verifyFile(ctx, target.LocationID, target.VersionID, &remaining)
			switch {
			case err == nil || errors.Is(err, ErrContentConflict):
				item.State, item.Verification = v.Outcome, &v
			case errors.Is(err, ErrVerificationVersion):
				item.State = "stale_version"
			case errors.Is(err, ErrVerificationBudget):
				item.State = "budget_exceeded"
			case ctx.Err() != nil:
				item.State = "cancelled"
			default:
				// 未取得字节证据：不推断缺失、损坏或离线。
				item.State = "not_verified"
			}
		}
		out.Items = append(out.Items, item)
	}
	out.ChargedBytes = out.BudgetBytes - remaining
	return out, nil
}
