package repository

import (
	"context"
	"log/slog"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Keep the operator's schedulable switch independent of the error state.
// Clearing this failure must not re-enable a manually stopped account.
func (r *accountRepository) PauseForUpstreamBalance(ctx context.Context, id int64, model string) error {
	result, err := r.sql.ExecContext(ctx, `UPDATE accounts SET status='error',error_message=$2,
 balance_probe_at=NOW()+INTERVAL '1 minute',balance_probe_model=$3,updated_at=NOW()
 WHERE id=$1 AND platform='openai' AND deleted_at IS NULL AND status='active' AND schedulable`, id, service.UpstreamBalancePauseReason, model)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n > 0 {
		r.pushBalanceAccountState(ctx, id)
	}
	return err
}

func (r *accountRepository) ClaimUpstreamBalanceChecks(ctx context.Context, limit int) ([]service.UpstreamBalanceCheck, error) {
	rows, err := r.sql.QueryContext(ctx, `WITH due AS (
 SELECT id FROM accounts WHERE platform='openai' AND deleted_at IS NULL AND schedulable
 AND status='error' AND error_message=$1 AND balance_probe_at<=NOW()
 ORDER BY balance_probe_at,id LIMIT $2 FOR UPDATE SKIP LOCKED
 )
 UPDATE accounts a SET balance_probe_at=NOW()+INTERVAL '1 minute'
 FROM due WHERE a.id=due.id RETURNING a.id,COALESCE(a.balance_probe_model,''),a.balance_probe_at`, service.UpstreamBalancePauseReason, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []service.UpstreamBalanceCheck
	for rows.Next() {
		var c service.UpstreamBalanceCheck
		if err := rows.Scan(&c.AccountID, &c.Model, &c.Lease); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *accountRepository) CompleteUpstreamBalanceCheck(ctx context.Context, c service.UpstreamBalanceCheck) (bool, error) {
	result, err := r.sql.ExecContext(ctx, `UPDATE accounts SET status='active',error_message='',
 balance_probe_at=NULL,balance_probe_model=NULL,updated_at=NOW()
 WHERE id=$1 AND balance_probe_at=$2 AND error_message=$3 AND status='error' AND schedulable
 AND deleted_at IS NULL AND platform='openai' AND balance_probe_at>NOW()`, c.AccountID, c.Lease, service.UpstreamBalancePauseReason)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err == nil && n > 0 {
		r.pushBalanceAccountState(ctx, c.AccountID)
	}
	return n > 0, err
}

func (r *accountRepository) pushBalanceAccountState(ctx context.Context, id int64) {
	if err := enqueueSchedulerOutbox(ctx, r.sql, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
		slog.Warn("scheduler balance update failed", "account_id", id, "error", err)
	}
	r.syncSchedulerAccountSnapshot(ctx, id)
}
