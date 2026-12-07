//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestRechargeBonusRecipientsAndPriority(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	svc := &PaymentService{entClient: client}
	addUser := func(email string) int64 {
		return client.User.Create().SetEmail(email).SetPasswordHash("hash").SaveX(ctx).ID
	}
	a, b := addUser("a@example.com"), addUser("b@example.com")
	expires := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	all := IssueRechargeBonusRequest{AllUsers: true, Percent: 10, Uses: 3, ExpiresAt: expires}
	n, err := svc.IssueRechargeBonus(ctx, all)
	require.NoError(t, err)
	require.EqualValues(t, 2, n)
	later := addUser("later@example.com")
	for _, id := range []int64{a, b} {
		grant, err := svc.AvailableRechargeBonus(ctx, id)
		require.NoError(t, err)
		require.Equal(t, 3, grant.RemainingUses)
	}
	grant, err := svc.AvailableRechargeBonus(ctx, later)
	require.NoError(t, err)
	require.Nil(t, grant)
	target := IssueRechargeBonusRequest{UserIDs: []int64{a}, Percent: 15, Uses: 1, ExpiresAt: expires.Add(time.Hour)}
	_, err = svc.IssueRechargeBonus(ctx, target)
	require.NoError(t, err)
	target.ExpiresAt = expires
	_, err = svc.IssueRechargeBonus(ctx, target)
	require.NoError(t, err)
	best, err := svc.AvailableRechargeBonus(ctx, a)
	require.NoError(t, err)
	require.Equal(t, 15, best.Percent)
	require.True(t, expires.Equal(best.ExpiresAt))
	coupons, err := svc.ListRechargeCoupons(ctx, a)
	require.NoError(t, err)
	require.Len(t, coupons, 3)
	require.Equal(t, best.ID, coupons[0].ID)
	require.Equal(t, 15, coupons[1].Percent)
	require.Equal(t, 10, coupons[2].Percent)

	target.UserIDs = []int64{b, 999999}
	_, err = svc.IssueRechargeBonus(ctx, target)
	require.Error(t, err)
	bGrant, err := svc.AvailableRechargeBonus(ctx, b)
	require.NoError(t, err)
	require.Equal(t, 10, bGrant.Percent, "invalid recipient rolls back the entire batch")
	target.UserIDs = []int64{b}
	target.ExpiresAt = time.Now().Add(-time.Second)
	_, err = svc.IssueRechargeBonus(ctx, target)
	require.Error(t, err)
	atExpiry, err := availableRechargeBonus(ctx, client, b, expires)
	require.NoError(t, err)
	require.Nil(t, atExpiry)
}

func TestRechargeBonusOrderLifecycle(t *testing.T) {
	for _, mode := range []string{"paid", "cancelled_then_paid", "expired_then_paid", "late_confirmation"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			entity := client.User.Create().SetEmail("buyer@example.com").SetPasswordHash("hash").SaveX(ctx)
			user := &User{ID: entity.ID, Email: entity.Email}
			var credited float64
			userRepo := &mockUserRepo{getByIDUser: user, updateBalanceFn: func(_ context.Context, id int64, amount float64) error {
				require.Equal(t, user.ID, id)
				credited += amount
				return nil
			}}
			redeem := NewRedeemService(&paymentFulfillmentRedeemRepo{}, userRepo, nil, &paymentFulfillmentRedeemCacheStub{}, nil, client, nil, nil)
			svc := &PaymentService{entClient: client, redeemService: redeem, userRepo: userRepo}
			expires := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
			_, err := svc.IssueRechargeBonus(ctx, IssueRechargeBonusRequest{UserIDs: []int64{user.ID}, Percent: 10, Uses: 1, ExpiresAt: expires})
			require.NoError(t, err)
			grant, err := svc.AvailableRechargeBonus(ctx, user.ID)
			require.NoError(t, err)
			req := CreateOrderRequest{UserID: user.ID, Amount: 100, OrderType: payment.OrderTypeBalance, ExpectedRechargeBonusID: grant.ID}
			create := func() (*dbent.PaymentOrder, error) {
				return svc.createOrderInTx(ctx, req, user, nil, &PaymentConfig{}, calculateCreditedBalance(req.Amount, 2), 100, 0, 100, nil)
			}
			order, err := create()
			require.NoError(t, err)
			require.Equal(t, 220.0, order.Amount)
			require.Equal(t, 100.0, order.PayAmount)
			require.Equal(t, 200.0, affiliateRebateBaseAmount(order))
			require.Equal(t, 100.0, calculateGatewayRefundAmount(order.Amount, order.PayAmount, 220, "CNY"))
			require.True(t, expires.Equal(order.ExpiresAt))
			_, err = create()
			require.Equal(t, "RECHARGE_BONUS_CHANGED", infraerrors.Reason(err))

			switch mode {
			case "cancelled_then_paid", "expired_then_paid":
				status := OrderStatusCancelled
				if mode == "expired_then_paid" {
					status = OrderStatusExpired
				}
				_, err = svc.cancelCore(ctx, order, status, "system", "test")
				require.NoError(t, err)
				_, err = svc.cancelCore(ctx, order, status, "system", "test repeated cancellation")
				require.NoError(t, err)
				// The returned use can be reserved by another order before the old callback.
				_, err = create()
				require.NoError(t, err)
			case "late_confirmation":
				order = client.PaymentOrder.UpdateOneID(order.ID).SetExpiresAt(time.Now().Add(-time.Second)).SaveX(ctx)
			}

			notify := &payment.PaymentNotification{OrderID: order.OutTradeNo, TradeNo: "trade", Amount: 100, Status: payment.NotificationStatusSuccess}
			require.NoError(t, svc.HandlePaymentNotification(ctx, notify, ""))
			require.NoError(t, svc.HandlePaymentNotification(ctx, notify, ""))
			final := client.PaymentOrder.GetX(ctx, order.ID)
			require.Equal(t, OrderStatusCompleted, final.Status)
			want := 200.0
			if mode == "paid" {
				want = 220
			}
			require.Equal(t, want, credited)
			require.Equal(t, want, final.Amount)
			remaining := 0
			if mode == "late_confirmation" {
				remaining = 1
			}
			require.Equal(t, remaining, client.RechargeBonusGrant.GetX(ctx, grant.ID).RemainingUses)
		})
	}
}

func TestChooseAndRevokeRechargeCoupon(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	s := &PaymentService{entClient: client}
	user := client.User.Create().SetEmail("choice@example.com").SetPasswordHash("hash").SaveX(ctx)
	other := client.User.Create().SetEmail("other@example.com").SetPasswordHash("hash").SaveX(ctx)
	for _, percent := range []int{10, 15, 20, 25} {
		_, err := s.IssueRechargeBonus(ctx, IssueRechargeBonusRequest{UserIDs: []int64{user.ID}, Percent: percent, Uses: 1, ExpiresAt: time.Now().Add(time.Hour)})
		require.NoError(t, err)
	}
	all, err := s.ListRechargeCoupons(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, all, 4)
	chosen := all[3]
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, OrderType: payment.OrderTypeBalance, ExpectedRechargeBonusID: chosen.ID}
	create := func() (*dbent.PaymentOrder, error) {
		return s.createOrderInTx(ctx, req, &User{ID: req.UserID}, nil, &PaymentConfig{}, 200, 100, 0, 100, nil)
	}
	req.UserID = other.ID
	_, err = create()
	require.Equal(t, "RECHARGE_BONUS_CHANGED", infraerrors.Reason(err))
	req.UserID = user.ID
	order, err := create()
	require.NoError(t, err)
	adminBefore, err := s.AdminRechargeCoupons(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, adminBefore, 4)
	require.Equal(t, 0, adminBefore[3].RemainingUses)
	require.Equal(t, chosen.ID, *order.RechargeBonusGrantID)
	require.Equal(t, 220.0, order.Amount)
	require.Equal(t, "COUPON_NOT_FOUND", infraerrors.Reason(s.RevokeRechargeCoupon(ctx, other.ID, chosen.ID)))
	require.NoError(t, s.RevokeRechargeCoupon(ctx, user.ID, chosen.ID))
	require.NoError(t, s.RevokeRechargeCoupon(ctx, user.ID, chosen.ID))
	require.Equal(t, 220.0, client.PaymentOrder.GetX(ctx, order.ID).Amount)
	_, err = s.cancelCore(ctx, order, OrderStatusCancelled, "system", "test")
	require.NoError(t, err)
	require.Equal(t, 1, client.RechargeBonusGrant.GetX(ctx, chosen.ID).RemainingUses)
	adminCoupons, err := s.AdminRechargeCoupons(ctx, user.ID)
	require.NoError(t, err)
	require.Len(t, adminCoupons, 3)
	_, err = create()
	require.Equal(t, "RECHARGE_BONUS_CHANGED", infraerrors.Reason(err))
	req.ExpectedRechargeBonusID = 0
	fallback, err := create()
	require.NoError(t, err)
	require.Equal(t, all[0].ID, *fallback.RechargeBonusGrantID)
}

func TestPaidRechargeWithoutCouponPreservesLastUse(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	entity := client.User.Create().SetEmail("coupon@example.com").SetPasswordHash("hash").SaveX(ctx)
	user := &User{ID: entity.ID, Email: entity.Email}
	var credited float64
	userRepo := &mockUserRepo{getByIDUser: user, updateBalanceFn: func(_ context.Context, _ int64, amount float64) error {
		credited += amount
		return nil
	}}
	redeem := NewRedeemService(&paymentFulfillmentRedeemRepo{}, userRepo, nil, &paymentFulfillmentRedeemCacheStub{}, nil, client, nil, nil)
	svc := &PaymentService{entClient: client, redeemService: redeem, userRepo: userRepo}
	deadline := time.Now().UTC().Add(time.Minute)
	_, err := svc.IssueRechargeBonus(ctx, IssueRechargeBonusRequest{UserIDs: []int64{user.ID}, Percent: 15, Uses: 1, ExpiresAt: deadline})
	require.NoError(t, err)
	grant, err := svc.AvailableRechargeBonus(ctx, user.ID)
	require.NoError(t, err)
	req := CreateOrderRequest{UserID: user.ID, OrderType: payment.OrderTypeBalance, Amount: 100, SkipRechargeCoupon: true, ExpectedRechargeBonusID: grant.ID}
	regular, err := svc.createOrderInTx(ctx, req, user, nil, &PaymentConfig{OrderTimeoutMin: 15}, 200, 100, 0, 100, nil)
	require.NoError(t, err)
	require.Nil(t, regular.RechargeBonusGrantID)
	require.Zero(t, regular.RechargeBonusAmount)
	require.True(t, regular.ExpiresAt.After(deadline))
	notify := &payment.PaymentNotification{OrderID: regular.OutTradeNo, TradeNo: "coupon-skip-trade", Amount: 100, Status: payment.NotificationStatusSuccess}
	require.NoError(t, svc.HandlePaymentNotification(ctx, notify, ""))
	require.Equal(t, 200.0, credited)
	require.Equal(t, 1, client.RechargeBonusGrant.GetX(ctx, grant.ID).RemainingUses)

	req.SkipRechargeCoupon = false
	withCoupon, err := svc.createOrderInTx(ctx, req, user, nil, &PaymentConfig{}, 200, 100, 0, 100, nil)
	require.NoError(t, err)
	require.Equal(t, 230.0, withCoupon.Amount)
	require.Zero(t, client.RechargeBonusGrant.GetX(ctx, grant.ID).RemainingUses)
}
