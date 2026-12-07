//go:build integration

package service

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestNegativeBalanceResetOnPostgres(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("SUB2API_FEATURE_TEST_DSN is required")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	// Temporary tables shadow the real tables for this connection only.
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TEMP TABLE users (id bigint PRIMARY KEY, balance numeric(20,8), deleted_at timestamptz, updated_at timestamptz);
		CREATE TEMP TABLE redeem_codes (code varchar(32) UNIQUE, type text, value numeric(20,8), status text, used_by bigint, used_at timestamptz, notes text, created_at timestamptz);
		INSERT INTO users (id,balance,deleted_at) VALUES (1,-0.00000001,NULL),(2,-4.25,NULL),(3,0,NULL),(4,19,NULL),(5,-10,NOW());
		ALTER TABLE redeem_codes ADD CONSTRAINT simulate_ledger_failure CHECK (value < 1);`)
	require.NoError(t, err)
	s := &adminServiceImpl{entClient: dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))}
	_, err = s.ResetNegativeBalances(ctx)
	require.Error(t, err)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM users WHERE balance < 0 AND deleted_at IS NULL").Scan(&count))
	require.Equal(t, 2, count)
	_, err = db.Exec("ALTER TABLE redeem_codes DROP CONSTRAINT simulate_ledger_failure")
	require.NoError(t, err)
	result, err := s.ResetNegativeBalances(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, result.Users)
	require.Equal(t, "4.25000001", result.Credit.String())
	again, err := s.ResetNegativeBalances(ctx)
	require.NoError(t, err)
	require.Zero(t, again.Users)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM users WHERE (id IN (1,2,3) AND balance=0) OR (id=4 AND balance=19) OR (id=5 AND balance=-10)").Scan(&count))
	require.Equal(t, 5, count)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM redeem_codes WHERE type=$1 AND status=$2 AND ((used_by=1 AND value=0.00000001) OR (used_by=2 AND value=4.25))", AdjustmentTypeAdminBalance, StatusUsed).Scan(&count))
	require.Equal(t, 2, count)
}
