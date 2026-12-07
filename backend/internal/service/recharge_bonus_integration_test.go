//go:build integration

package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestConcurrentRechargeBonusCheckout(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("SUB2API_FEATURE_TEST_DSN is required")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	entity := client.User.Create().SetEmail(fmt.Sprintf("bonus-%d@example.com", time.Now().UnixNano())).SetPasswordHash("test").SaveX(ctx)
	t.Cleanup(func() {
		_, err := db.Exec("DELETE FROM payment_orders WHERE user_id=$1", entity.ID)
		require.NoError(t, err)
		_, err = db.Exec("DELETE FROM users WHERE id=$1", entity.ID)
		require.NoError(t, err)
	})
	svc := &PaymentService{entClient: client}
	_, err = svc.IssueRechargeBonus(ctx, IssueRechargeBonusRequest{UserIDs: []int64{entity.ID}, Percent: 15, Uses: 1, ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	grant, err := svc.AvailableRechargeBonus(ctx, entity.ID)
	require.NoError(t, err)
	user := &User{ID: entity.ID, Email: entity.Email}
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, ExpectedRechargeBonusID: grant.ID, OrderType: payment.OrderTypeBalance}
	start := make(chan struct{})
	type checkout struct {
		order *dbent.PaymentOrder
		err   error
	}
	const attempts = 12
	result := make(chan checkout, attempts)
	for range attempts {
		go func() {
			<-start
			o, err := svc.createOrderInTx(ctx, req, user, nil, &PaymentConfig{MaxPendingOrders: attempts + 1}, 200, 100, 0, 100, nil)
			result <- checkout{o, err}
		}()
	}
	close(start)
	wins := 0
	for range attempts {
		got := <-result
		if got.err != nil {
			require.Equal(t, "RECHARGE_BONUS_CHANGED", infraerrors.Reason(got.err), got.err)
		} else {
			wins++
			require.Equal(t, 230.0, got.order.Amount)
			require.Equal(t, 100.0, got.order.PayAmount)
		}
	}
	require.Equal(t, 1, wins)
	require.Zero(t, client.RechargeBonusGrant.GetX(ctx, grant.ID).RemainingUses)
}
