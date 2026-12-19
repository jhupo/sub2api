package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type SupportTicketService struct{ db *sql.DB }

func NewSupportTicketService(db *sql.DB) *SupportTicketService { return &SupportTicketService{db: db} }

// Staff is selected by the authenticated route, never by the request body.
type TicketActor struct {
	ID    int64
	Staff bool
}

type TicketInput struct {
	Title     string `json:"title"`
	Category  string `json:"category"`
	RequestID string `json:"request_id"`
	Body      string `json:"body"`
}

type SupportTicket struct {
	ID        int64           `json:"id"`
	UserID    int64           `json:"user_id"`
	Email     string          `json:"email,omitempty"`
	Title     string          `json:"title"`
	Category  string          `json:"category"`
	RequestID string          `json:"request_id"`
	Status    string          `json:"status"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	Messages  []TicketMessage `json:"messages,omitempty"`
}

type TicketMessage struct {
	ID        int64     `json:"id"`
	FromStaff bool      `json:"from_staff"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

var (
	errTicketMissing = infraerrors.NotFound("TICKET_NOT_FOUND", "Ticket not found")
	errTicketInvalid = infraerrors.BadRequest("TICKET_INVALID", "Invalid ticket details")
	errTicketState   = infraerrors.Conflict("TICKET_STATE", "Ticket status changed. Refresh before continuing.")
)

func ticketTextValid(s string, maxLen int) bool {
	return s != "" && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= maxLen
}

func (s *SupportTicketService) Create(ctx context.Context, owner int64, input TicketInput) (int64, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.RequestID = strings.TrimSpace(input.RequestID)
	input.Body = strings.TrimSpace(input.Body)
	switch input.Category {
	case "api", "billing", "account", "other":
	default:
		return 0, errTicketInvalid
	}
	if owner <= 0 || !ticketTextValid(input.Title, 120) || !ticketTextValid(input.Body, 5000) ||
		(input.RequestID != "" && !ticketTextValid(input.RequestID, 128)) || strings.ContainsAny(input.Title+input.RequestID, "\r\n") {
		return 0, errTicketInvalid
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `WITH created AS (
  INSERT INTO support_tickets(user_id,title,category,request_id) VALUES($1,$2,$3,$4) RETURNING id
 ) INSERT INTO support_ticket_messages(ticket_id,author_id,from_staff,body)
 SELECT id,$1,false,$5 FROM created RETURNING ticket_id`, owner, input.Title, input.Category, input.RequestID, input.Body).Scan(&id)
	return id, err
}

const ticketColumns = `t.id,t.user_id,CASE WHEN $2 THEN u.email ELSE '' END,t.title,t.category,t.request_id,t.status,t.created_at,t.updated_at`

func (t *SupportTicket) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&t.ID, &t.UserID, &t.Email, &t.Title, &t.Category, &t.RequestID, &t.Status, &t.CreatedAt, &t.UpdatedAt)
}

func (s *SupportTicketService) List(ctx context.Context, a TicketActor, status, query string, page, size int) ([]SupportTicket, int64, error) {
	switch status {
	case "", "pending", "replied", "closed":
	default:
		return nil, 0, errTicketInvalid
	}
	query = strings.TrimSpace(query)
	if a.ID <= 0 || page < 1 || size < 1 || size > 200 || (query != "" && !ticketTextValid(query, 160)) {
		return nil, 0, errTicketInvalid
	}
	const scope = ` FROM support_tickets t JOIN users u ON u.id=t.user_id
 WHERE (t.user_id=$1 OR $2) AND ($3='' OR t.status=$3)
 AND ($4='' OR t.id::text=ltrim($4,'#') OR strpos(lower(t.title),lower($4))>0 OR t.request_id=$4
 OR ($2 AND strpos(lower(u.email),lower($4))>0))`
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+scope, a.ID, a.Staff, status, query).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+ticketColumns+scope+" ORDER BY t.updated_at DESC,t.id DESC LIMIT $5 OFFSET $6", a.ID, a.Staff, status, query, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []SupportTicket{}
	for rows.Next() {
		var t SupportTicket
		if err := t.scan(rows); err != nil {
			return nil, 0, err
		}
		items = append(items, t)
	}
	return items, total, rows.Err()
}

func (s *SupportTicketService) Detail(ctx context.Context, a TicketActor, id int64) (*SupportTicket, error) {
	if a.ID <= 0 {
		return nil, errTicketMissing
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var t SupportTicket
	err = t.scan(tx.QueryRowContext(ctx, "SELECT "+ticketColumns+` FROM support_tickets t JOIN users u ON u.id=t.user_id
 WHERE (t.user_id=$1 OR $2) AND t.id=$3`, a.ID, a.Staff, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errTicketMissing
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,from_staff,body,created_at FROM support_ticket_messages WHERE ticket_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var msg TicketMessage
		if err := rows.Scan(&msg.ID, &msg.FromStaff, &msg.Body, &msg.CreatedAt); err != nil {
			return nil, err
		}
		t.Messages = append(t.Messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &t, tx.Commit()
}

func (s *SupportTicketService) Update(ctx context.Context, a TicketActor, id int64, action, body string) error {
	if a.ID <= 0 {
		return errTicketMissing
	}
	body = strings.TrimSpace(body)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var current string
	err = tx.QueryRowContext(ctx, `SELECT status FROM support_tickets WHERE id=$1 AND (user_id=$2 OR $3) FOR UPDATE`, id, a.ID, a.Staff).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return errTicketMissing
	}
	if err != nil {
		return err
	}
	next := "pending"
	switch action {
	case "reply":
		if !ticketTextValid(body, 5000) {
			return errTicketInvalid
		}
		if current == "closed" {
			return errTicketState
		}
		if a.Staff {
			next = "replied"
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO support_ticket_messages(ticket_id,author_id,from_staff,body) VALUES ($1,$2,$3,$4)`, id, a.ID, a.Staff, body); err != nil {
			return err
		}
	case "close":
		if current == "closed" {
			return errTicketState
		}
		next = "closed"
	case "reopen":
		if current != "closed" {
			return errTicketState
		}
	default:
		return errTicketInvalid
	}
	if _, err = tx.ExecContext(ctx, "UPDATE support_tickets SET status=$1,updated_at=clock_timestamp() WHERE id=$2", next, id); err != nil {
		return err
	}
	return tx.Commit()
}
