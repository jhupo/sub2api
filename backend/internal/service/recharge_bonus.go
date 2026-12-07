package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/rechargebonusgrant"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

type IssueRechargeBonusRequest struct {
	AllUsers  bool      `json:"all_users"`
	UserIDs   []int64   `json:"user_ids"`
	Percent   int       `json:"percent"`
	Uses      int       `json:"uses"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *PaymentService) IssueRechargeBonus(ctx context.Context, req IssueRechargeBonusRequest) (int64, error) {
	if req.Percent <= 0 || req.Percent > math.MaxInt32 || req.Uses <= 0 || req.Uses > math.MaxInt32 || !req.ExpiresAt.After(time.Now()) {
		return 0, infraerrors.BadRequest("INVALID_RECHARGE_BONUS", "a positive percentage, positive use count and future expiry are required")
	}
	if req.AllUsers == (len(req.UserIDs) > 0) {
		return 0, infraerrors.BadRequest("INVALID_RECHARGE_RECIPIENTS", "choose existing users or specify user IDs")
	}
	// One INSERT ... SELECT fixes the recipients at issue time, including for a site-wide grant.
	args := []any{req.Percent, req.Uses, req.ExpiresAt.UTC(), time.Now().UTC()}
	query := `INSERT INTO recharge_bonus_grants (user_id, percent, total_uses, remaining_uses, expires_at, created_at)
		SELECT id, $1, $2, $2, $3, $4 FROM users WHERE deleted_at IS NULL`
	if !req.AllUsers {
		params := make([]string, 0, len(req.UserIDs))
		for _, id := range req.UserIDs {
			if id <= 0 {
				return 0, infraerrors.BadRequest("INVALID_RECHARGE_RECIPIENTS", "invalid user ID")
			}
			args = append(args, id)
			params = append(params, "$"+strconv.Itoa(len(args)))
		}
		query += " AND id IN (" + strings.Join(params, ",") + ")"
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Client().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("issue recharge bonus: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if !req.AllUsers && count != int64(len(req.UserIDs)) {
		return 0, infraerrors.BadRequest("INVALID_RECHARGE_RECIPIENTS", "some users were missing or duplicated")
	}
	return count, tx.Commit()
}

func availableRechargeCoupons(client *dbent.Client, userID int64, now time.Time) *dbent.RechargeBonusGrantQuery {
	return client.RechargeBonusGrant.Query().Where(
		rechargebonusgrant.UserID(userID), rechargebonusgrant.RevokedAtIsNil(), rechargebonusgrant.RemainingUsesGT(0), rechargebonusgrant.ExpiresAtGT(now),
	).Order(dbent.Desc(rechargebonusgrant.FieldPercent), dbent.Asc(rechargebonusgrant.FieldExpiresAt), dbent.Asc(rechargebonusgrant.FieldID))
}

func (s *PaymentService) ListRechargeCoupons(ctx context.Context, userID int64) ([]*dbent.RechargeBonusGrant, error) {
	return availableRechargeCoupons(s.entClient, userID, time.Now().UTC()).All(ctx)
}

func availableRechargeBonus(ctx context.Context, client *dbent.Client, userID int64, now time.Time) (*dbent.RechargeBonusGrant, error) {
	grant, err := availableRechargeCoupons(client, userID, now).First(ctx)
	if dbent.IsNotFound(err) {
		return nil, nil
	}
	return grant, err
}

func (s *PaymentService) AvailableRechargeBonus(ctx context.Context, userID int64) (*dbent.RechargeBonusGrant, error) {
	return availableRechargeBonus(ctx, s.entClient, userID, time.Now().UTC())
}

type AdminRechargeCoupon struct {
	ID            int64     `json:"id"`
	Percent       int       `json:"percent"`
	RemainingUses int       `json:"remaining_uses"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// AdminRechargeCoupons includes exhausted grants: a pending order may still return a use.
func (s *PaymentService) AdminRechargeCoupons(ctx context.Context, userID int64) ([]AdminRechargeCoupon, error) {
	coupons := []AdminRechargeCoupon{}
	err := s.entClient.RechargeBonusGrant.Query().Where(rechargebonusgrant.UserID(userID),
		rechargebonusgrant.RevokedAtIsNil(), rechargebonusgrant.ExpiresAtGT(time.Now().UTC())).
		Order(dbent.Desc(rechargebonusgrant.FieldRemainingUses), dbent.Asc(rechargebonusgrant.FieldExpiresAt), dbent.Asc(rechargebonusgrant.FieldID)).
		Select(rechargebonusgrant.FieldID, rechargebonusgrant.FieldPercent, rechargebonusgrant.FieldRemainingUses, rechargebonusgrant.FieldExpiresAt).Scan(ctx, &coupons)
	return coupons, err
}

func (s *PaymentService) RevokeRechargeCoupon(ctx context.Context, userID, couponID int64) error {
	grant := rechargebonusgrant.And(rechargebonusgrant.ID(couponID), rechargebonusgrant.UserID(userID))
	n, err := s.entClient.RechargeBonusGrant.Update().Where(grant, rechargebonusgrant.RevokedAtIsNil()).
		SetRevokedAt(time.Now().UTC()).Save(ctx)
	if err != nil || n > 0 {
		return err
	}
	exists, err := s.entClient.RechargeBonusGrant.Query().Where(grant).Exist(ctx)
	if err == nil && !exists {
		return infraerrors.NotFound("COUPON_NOT_FOUND", "coupon not found for this user")
	}
	return err
}

func reserveRechargeBonus(ctx context.Context, tx *dbent.Tx, userID int64, expectedID int64, base float64) (*dbent.RechargeBonusGrant, float64, error) {
	for {
		query := availableRechargeCoupons(tx.Client(), userID, time.Now().UTC())
		if expectedID != 0 {
			query = query.Where(rechargebonusgrant.ID(expectedID))
		}
		grant, err := query.First(ctx)
		if dbent.IsNotFound(err) {
			if expectedID != 0 {
				return nil, 0, infraerrors.Conflict("RECHARGE_BONUS_CHANGED", "selected coupon is no longer available")
			}
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		bonus := decimal.NewFromFloat(base).Mul(decimal.NewFromInt(int64(grant.Percent))).Shift(-2).Round(2).InexactFloat64()
		if bonus == 0 {
			return nil, 0, nil
		}
		count, err := tx.RechargeBonusGrant.Update().Where(rechargebonusgrant.ID(grant.ID), rechargebonusgrant.RevokedAtIsNil(),
			rechargebonusgrant.RemainingUsesGT(0), rechargebonusgrant.ExpiresAtGT(time.Now().UTC()),
		).AddRemainingUses(-1).Save(ctx)
		if err != nil {
			return nil, 0, err
		}
		if count == 1 {
			return grant, bonus, nil
		}
		// Another checkout took the last use or the deadline passed between read and update.
	}
}

// transitionRechargeOrder releases an unused reservation in the same transaction as
// the status change. A late callback for a previously cancelled order can only credit
// the base amount. Paid fulfillment retries retain their original bonus.
func (s *PaymentService) transitionRechargeOrder(ctx context.Context, order *dbent.PaymentOrder, paid bool, now time.Time, transition func(*dbent.Client) (int, error)) (int, error) {
	if order.RechargeBonusGrantID == nil || (paid && now.Before(order.ExpiresAt)) {
		return transition(s.entClient)
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	count, err := transition(tx.Client())
	if err != nil || count == 0 {
		return count, err
	}
	// A concurrent cancellation may already have returned this exact reservation.
	updated, err := tx.PaymentOrder.Update().Where(paymentorder.ID(order.ID), paymentorder.RechargeBonusGrantID(*order.RechargeBonusGrantID)).
		AddAmount(-order.RechargeBonusAmount).ClearRechargeBonusGrantID().SetRechargeBonusPercent(0).SetRechargeBonusAmount(0).Save(ctx)
	if err != nil {
		return 0, err
	}
	if updated > 0 {
		if err := tx.RechargeBonusGrant.UpdateOneID(*order.RechargeBonusGrantID).AddRemainingUses(1).Exec(ctx); err != nil {
			return 0, err
		}
	}
	return count, tx.Commit()
}
