//go:build unit

package repository

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUpstreamBalanceLease(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("local postgres required")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	exec := func(q string) { t.Helper(); _, err := db.Exec(q); require.NoError(t, err) }
	exec(`CREATE TEMP TABLE accounts(id bigint,platform text,status text,schedulable bool,error_message text,deleted_at timestamptz,updated_at timestamptz);
 CREATE TEMP TABLE scheduler_outbox(event_type text,account_id bigint,group_id bigint,payload jsonb,dedup_key text UNIQUE);
 INSERT INTO accounts(id,platform,status,schedulable) VALUES(1,'openai','active',true),(2,'gemini','active',true);`)
	raw, err := os.ReadFile("../../migrations/256_upstream_balance_checks.sql")
	require.NoError(t, err)
	exec(string(raw))
	r := &accountRepository{sql: db}
	ctx := context.Background()
	require.NoError(t, r.PauseForUpstreamBalance(ctx, 1, "gpt-6.2-sol"))
	claim := func(n int) []service.UpstreamBalanceCheck {
		t.Helper()
		items, err := r.ClaimUpstreamBalanceChecks(ctx, 10)
		require.NoError(t, err)
		require.Len(t, items, n)
		return items
	}
	claim(0)
	due := func() { exec("UPDATE accounts SET balance_probe_at=NOW() WHERE id=1") }
	due()
	first := claim(1)[0]
	require.Equal(t, "gpt-6.2-sol", first.Model)
	claim(0)
	due()
	second := claim(1)[0]
	ok, err := r.CompleteUpstreamBalanceCheck(ctx, first)
	require.NoError(t, err)
	require.False(t, ok)
	exec("UPDATE accounts SET schedulable=false WHERE id=1")
	ok, err = r.CompleteUpstreamBalanceCheck(ctx, second)
	require.NoError(t, err)
	require.False(t, ok)
	due()
	claim(0)
	exec("UPDATE accounts SET schedulable=true WHERE id=1")
	third := claim(1)[0]
	ok, err = r.CompleteUpstreamBalanceCheck(ctx, third)
	require.NoError(t, err)
	require.True(t, ok)
	claim(0)
	require.NoError(t, r.PauseForUpstreamBalance(ctx, 2, "gemini-2.5-flash"))
	exec("UPDATE accounts SET balance_probe_at=NOW() WHERE id=2")
	gemini := claim(1)[0]
	require.Equal(t, "gemini-2.5-flash", gemini.Model)
	ok, err = r.CompleteUpstreamBalanceCheck(ctx, gemini)
	require.NoError(t, err)
	require.True(t, ok)
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM accounts WHERE status='active' AND schedulable").Scan(&n))
	require.Equal(t, 2, n)
}
