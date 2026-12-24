package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Mohith-c7/quittance/internal/httpx"
	"github.com/Mohith-c7/quittance/internal/store"
)

// Record adds an event in the transaction of the change that it describes, so that neither exists without
// the other.
func Record(ctx context.Context, tx store.Tx, e Event) error {
	details, err := json.Marshal(e.Details)
	if err != nil {
		return fmt.Errorf("encode details of audit event %s: %w", e.Action, err)
	}
	if e.Details == nil {
		details = []byte("{}")
	}
	var targetType *string
	if e.TargetType != "" {
		targetType = new(string(e.TargetType))
	}
	var clientIP *netip.Addr
	if ip := httpx.ClientIP(ctx); ip.IsValid() {
		clientIP = &ip
	}
	var requestID *string
	if id := httpx.RequestID(ctx); id != "" {
		requestID = &id
	}
	if _, err := tx.Exec(ctx, `
		insert into public.audit_events
			(id, org_id, occurred_at, action, actor_user_id, target_type, target_id, details, client_ip, request_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		uuid.NewV7(), orNull(e.OrgID), e.At, string(e.Action), orNull(e.ActorID), targetType, orNull(e.TargetID),
		string(details), clientIP, requestID,
	); err != nil {
		return fmt.Errorf("record audit event %s: %w", e.Action, err)
	}
	return nil
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil() {
		return nil
	}
	return &id
}

type filter struct {
	action   *string
	actor    *uuid.UUID
	from, to *time.Time
}

type person struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
}

type target struct {
	Type TargetType `json:"type"`
	ID   uuid.UUID  `json:"id"`
	// Email is set for a user.
	Email string `json:"email,omitempty"`
}

type entry struct {
	ID         uuid.UUID         `json:"id"`
	OccurredAt time.Time         `json:"occurredAt"`
	Action     Action            `json:"action"`
	Actor      *person           `json:"actor,omitempty"`
	Target     *target           `json:"target,omitempty"`
	Details    map[string]string `json:"details"`
	ClientIP   string            `json:"clientIp,omitempty"`
	RequestID  string            `json:"requestId,omitempty"`
}

func (e entry) position() httpx.Position { return httpx.Position{Time: e.OccurredAt, ID: e.ID} }

// list returns the newest events first, and one more than the page holds if there are more.
func list(ctx context.Context, tx store.Tx, orgID uuid.UUID, f filter, page httpx.Page) ([]entry, error) {
	var afterTime *time.Time
	var afterID *uuid.UUID
	if page.After != nil {
		afterTime, afterID = &page.After.Time, &page.After.ID
	}
	rows, err := tx.Query(ctx, `
		select e.id, e.occurred_at, e.action, e.actor_user_id, a.email, e.target_type, e.target_id, t.email,
		       e.details, e.client_ip, e.request_id
		from public.audit_events e
		left join public.users a on a.id = e.actor_user_id
		left join public.users t on t.id = e.target_id and e.target_type = 'user'
		where e.org_id = $1
		  and ($2::text is null or e.action = $2)
		  and ($3::uuid is null or e.actor_user_id = $3)
		  and ($4::timestamptz is null or e.occurred_at >= $4)
		  and ($5::timestamptz is null or e.occurred_at < $5)
		  and ($6::timestamptz is null or (e.occurred_at, e.id) < ($6, $7::uuid))
		order by e.occurred_at desc, e.id desc
		limit $8`,
		orgID, f.action, f.actor, f.from, f.to, afterTime, afterID, page.Limit+1)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		var actorID, targetID, requestID *uuid.UUID
		var actorEmail, targetType, targetEmail *string
		var details []byte
		var ip *netip.Addr
		if err := row.Scan(&e.ID, &e.OccurredAt, &e.Action, &actorID, &actorEmail, &targetType, &targetID, &targetEmail,
			&details, &ip, &requestID); err != nil {
			return entry{}, err
		}
		if err := json.Unmarshal(details, &e.Details); err != nil {
			return entry{}, fmt.Errorf("decode details: %w", err)
		}
		e.OccurredAt = e.OccurredAt.UTC()
		if actorID != nil && actorEmail != nil {
			e.Actor = &person{UserID: *actorID, Email: *actorEmail}
		}
		if targetType != nil && targetID != nil {
			e.Target = &target{Type: TargetType(*targetType), ID: *targetID}
			if targetEmail != nil {
				e.Target.Email = *targetEmail
			}
		}
		if ip != nil {
			e.ClientIP = ip.String()
		}
		if requestID != nil {
			e.RequestID = requestID.String()
		}
		return e, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	return entries, nil
}
