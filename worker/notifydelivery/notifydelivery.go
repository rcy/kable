package notifydelivery

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"oj/api"
	"oj/app"
	"oj/services/email"
	"strings"
	"time"

	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

type NotifyDeliveryArgs struct {
	ID int64 `json:"id"`
}

func (NotifyDeliveryArgs) Kind() string { return "notify_delivery" }

type Worker struct {
	river.WorkerDefaults[NotifyDeliveryArgs]
	Queries *api.Queries
	Conn    *pgxpool.Pool
}

func (w *Worker) Work(ctx context.Context, job *river.Job[NotifyDeliveryArgs]) error {
	log.Printf("handleNotifyDelivery job id: %d, delivery id: %d", job.ID, job.Args.ID)

	var delivery struct {
		ID             int64
		RecipientID    int64 `db:"recipient_id"`
		Username       string
		Email          *string
		SenderID       int64  `db:"sender_id"`
		SenderUsername string `db:"sender_username"`
		Body           string
		SentAt         *time.Time `db:"sent_at"`
	}

	err := pgxscan.Get(ctx, w.Conn, &delivery, `
select
  d.id,
  r.username username,
  r.email email,
  r.id recipient_id,
  s.id sender_id,
  s.username sender_username,
  m.body body,
  sent_at sent_at
from deliveries d
join users r on r.id = d.recipient_id
join users s on s.id = d.sender_id
join messages m on m.id = d.message_id
where d.id = $1`, job.Args.ID)
	if err != nil {
		return err
	}

	if delivery.SenderID == delivery.RecipientID {
		return nil
	}

	if delivery.SentAt != nil {
		return nil
	}

	// Only email once per unread burst: if the recipient already has an earlier
	// unread delivery, we've already notified about this conversation. This
	// stops a fast back-and-forth from sending an email per message.
	var hasEarlierUnread bool
	err = pgxscan.Get(ctx, w.Conn, &hasEarlierUnread, `
select exists(
  select 1 from deliveries
  where recipient_id = $1 and sent_at is null and id < $2
)`, delivery.RecipientID, delivery.ID)
	if err != nil {
		return err
	}
	if hasEarlierUnread {
		return nil
	}

	link := app.AbsoluteURL(url.URL{Path: fmt.Sprintf("/deliveries/%d", delivery.ID)})

	if delivery.Email == nil {
		recipient, err := w.Queries.UserByID(ctx, delivery.RecipientID)
		if err != nil {
			return err
		}
		parents, err := w.Queries.ParentsByKidID(ctx, recipient.ID)
		if err != nil {
			return err
		}
		subject := fmt.Sprintf("%s sent your child, %s, a message", delivery.SenderUsername, recipient.Username)
		emailBody := fmt.Sprintf("%s\n\nclick here to reply: %s", delivery.Body, link.String())
		seen := make(map[string]struct{}, len(parents))
		for _, p := range parents {
			if p.ID == delivery.SenderID {
				continue
			}
			addr := strings.TrimSpace(p.Email.String)
			if addr == "" {
				continue
			}
			key := strings.ToLower(addr)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if err := email.Send(subject, emailBody, addr); err != nil {
				return err
			}
		}
		return nil
	}

	addr := strings.TrimSpace(*delivery.Email)
	if addr == "" {
		return nil
	}
	subject := fmt.Sprintf("%s sent you a message", delivery.SenderUsername)
	emailBody := fmt.Sprintf("%s\n\nclick here to reply: %s", delivery.Body, link.String())
	return email.Send(subject, emailBody, addr)
}
