//go:build unit

package service

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSupportTicketLifeCycle(t *testing.T) {
	dsn := os.Getenv("SUB2API_FEATURE_TEST_DSN")
	if dsn == "" {
		t.Skip("local postgres required")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	exec := func(q string) { t.Helper(); _, err := db.Exec(q); require.NoError(t, err) }
	exec(`CREATE TEMP TABLE users(id bigint primary key,email text);INSERT INTO users VALUES(1,'user@example.org'),(2,'other@example.org'),(3,'admin@example.org');`)
	raw, err := os.ReadFile("../../migrations/257_support_tickets.sql")
	require.NoError(t, err)
	exec(strings.ReplaceAll(string(raw), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE"))
	ctx := context.Background()
	svc := NewSupportTicketService(db)
	owner, other, staff := TicketActor{ID: 1}, TicketActor{ID: 2}, TicketActor{ID: 3, Staff: true}
	_, err = svc.Create(ctx, 1, TicketInput{Category: "api", Title: " ", Body: "empty"})
	require.ErrorIs(t, err, errTicketInvalid)
	id, err := svc.Create(ctx, 1, TicketInput{Category: "api", Title: " Model ", Body: "Error", RequestID: "req-1"})
	require.NoError(t, err)
	_, err = svc.Detail(ctx, other, id)
	require.ErrorIs(t, err, errTicketMissing)
	for _, action := range []string{"close", "reply", "reopen"} {
		require.ErrorIs(t, svc.Update(ctx, other, id, action, "hi"), errTicketMissing)
	}
	items, n, err := svc.List(ctx, other, "", "", 1, 20)
	require.NoError(t, err)
	require.Empty(t, items)
	require.Zero(t, n)
	items, n, err = svc.List(ctx, staff, "pending", "user@", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Equal(t, "user@example.org", items[0].Email)
	require.NoError(t, svc.Update(ctx, staff, id, "reply", "Try again"))
	ticket, err := svc.Detail(ctx, owner, id)
	require.NoError(t, err)
	require.Empty(t, ticket.Email)
	require.Equal(t, "replied", ticket.Status)
	require.Len(t, ticket.Messages, 2)
	require.True(t, ticket.Messages[1].FromStaff)
	require.NoError(t, svc.Update(ctx, owner, id, "reply", "More info"))
	require.NoError(t, svc.Update(ctx, staff, id, "close", ""))
	require.ErrorIs(t, svc.Update(ctx, owner, id, "reply", "Late"), errTicketState)
	require.NoError(t, svc.Update(ctx, owner, id, "reopen", ""))
	ticket, err = svc.Detail(ctx, staff, id)
	require.NoError(t, err)
	require.Len(t, ticket.Messages, 3)
	require.Equal(t, "pending", ticket.Status)
}
