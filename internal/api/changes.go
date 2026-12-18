package api

// Changing members: everything here is for the board. It follows
// membership's API (docs/api.md there), with Kilta's books where they differ:
// a fee is a subscription to one of the lab's plans, and a ledger entry is a
// balanced journal entry that is reversed rather than edited.
//
// Versions and conflicts. Every member has a version, in the body and as an
// ETag. A write to the member's details, status or fees may send
// If-Match: "<version>"; if the member has changed since, nothing changes and
// the answer is 412 with the current version as the ETag. Without If-Match
// the write goes ahead. Ledger entries only append, so they neither check nor
// raise the version. Every change is recorded with who made it, and read
// back at GET /api/members/{id}/history.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// MemberDetailMore is the rest of a member in full: the details only the
// board changes, and their membership history.
type MemberDetailMore struct {
	Phone            string     `json:"phone,omitempty"`
	Municipality     string     `json:"municipality,omitempty"`
	BirthYear        int64      `json:"birthYear,omitempty"`
	Notes            string     `json:"notes,omitempty"`
	Intervals        []Interval `json:"intervals" doc:"When they have been a member, oldest first."`
	ReferenceAliases []string   `json:"referenceAliases" doc:"Older references their payments may still carry."`
}

// Interval is a span of membership.
type Interval struct {
	StartedOn date.Date  `json:"startedOn" format:"date"`
	EndedOn   *date.Date `json:"endedOn,omitempty" format:"date"`
	Reason    string     `json:"reason,omitempty" doc:"joined or resumed while it runs; paused, unpaid or resigned once it has ended."`
}

func moreDetail(ctx context.Context, l *lab.Lab, m labdb.Member, intervals []membership.Interval) (MemberDetailMore, error) {
	aliases, err := l.Q.ReferenceAliases(ctx, m.ID)
	if err != nil {
		return MemberDetailMore{}, err
	}
	more := MemberDetailMore{
		Phone: m.Phone.String, Municipality: m.Municipality.String, BirthYear: m.BirthYear.Int64, Notes: m.Notes.String,
		Intervals: make([]Interval, len(intervals)), ReferenceAliases: aliases,
	}
	if more.ReferenceAliases == nil {
		more.ReferenceAliases = []string{}
	}
	for i, iv := range intervals {
		more.Intervals[i] = Interval{StartedOn: iv.StartedOn, EndedOn: iv.EndedOn, Reason: iv.Reason}
	}
	return more, nil
}

// Nullable is a field a PATCH may leave out, set, or clear with null.
type Nullable[T any] struct {
	Sent  bool
	Null  bool
	Value T
}

// UnmarshalJSON notes that the field was sent, and whether as null.
func (n *Nullable[T]) UnmarshalJSON(b []byte) error {
	n.Sent = true
	if bytes.Equal(b, []byte("null")) {
		n.Null = true
		return nil
	}
	return json.Unmarshal(b, &n.Value)
}

// Schema is T's, allowing null.
func (n Nullable[T]) Schema(r huma.Registry) *huma.Schema {
	s := r.Schema(reflect.TypeOf(n.Value), true, "")
	s.Nullable = true
	return s
}

func (n Nullable[T]) ptr() *T {
	if !n.Sent {
		return nil
	}
	return &n.Value // the zero value when null, which clears
}

func registerChanges(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "create-member", Method: http.MethodPost, Path: "/api/members",
		Summary: "Add a member or an applicant", Tags: []string{"Members"}, DefaultStatus: http.StatusCreated,
		Description: "Only a name is required. An applicant has a record and a reference but no membership " +
			"yet, so is never charged; make them a member with the status operation.",
	}, createMember)

	huma.Register(api, huma.Operation{
		OperationID: "update-member", Method: http.MethodPatch, Path: "/api/members/{id}",
		Summary: "Change a member's details", Tags: []string{"Members"},
		Description: "Fields left out are left alone; null or an empty string clears one. The reference never changes.",
	}, updateMember)

	huma.Register(api, huma.Operation{
		OperationID: "set-member-status", Method: http.MethodPost, Path: "/api/members/{id}/status",
		Summary: "Change a member's status", Tags: []string{"Members"},
		Description: "active starts a membership on `on` (default today): an applicant joins, and a paused, unpaid " +
			"or former member returns, this way. paused, unpaid and former end it on `on`; a charge that falls on " +
			"that day is still charged. If the member is already not active, only the reason changes, and the end " +
			"date too if `on` is given. Nobody becomes an applicant again.",
	}, setStatus)

	for _, op := range []struct{ id, path, summary, kind string }{
		{"post-member-entry", "/api/members/{id}/entries", "Post a payment or an adjustment", ""},
		{"post-member-payment", "/api/members/{id}/payments", "Record a payment", kindPayment},
	} {
		huma.Register(api, huma.Operation{
			OperationID: op.id, Method: http.MethodPost, Path: op.path, Summary: op.summary, Tags: []string{"Ledger"},
			Description: "A payment is money that came in: it credits the member's account, or the invoice its " +
				"reference or invoiceId names, and is debited to the bank (or accountCode). The same source and " +
				"sourceId twice is a duplicate and is not recorded again. An adjustment corrects the account by hand, " +
				"from the member's side: positive is in their favour, negative adds to what they owe; the other side " +
				"is membership income unless accountCode says otherwise (credit losses for a write-off). " +
				"Nothing is ever edited or deleted: reverse an entry instead. Entries do not change the version.",
		}, postEntry(op.kind))
	}

	huma.Register(api, huma.Operation{
		OperationID: "post-opening-balance", Method: http.MethodPost, Path: "/api/members/{id}/opening-balance",
		Summary: "Post a member's opening balance", Tags: []string{"Ledger"}, DefaultStatus: http.StatusCreated,
		Description: "The member's balance on the day Kilta takes over their account, counting every fee and " +
			"payment up to and including that day. What the member's past entries up to that day do not explain " +
			"is posted, once, against the opening balances account: all of it for a member with none, and nothing " +
			"(status explained) when they explain all of it. Apart from past entries it must be the first thing " +
			"on the account: a member with any other entry on or before the day is 409, as is a member who has " +
			"one already. Bank imports credit members only with payments after the latest opening balance or " +
			"past entry, so post them before importing bank data that reaches back that far; once bank payments " +
			"credit members from a day, an opening balance on or after it is 409.",
	}, postOpeningBalance)

	huma.Register(api, huma.Operation{
		OperationID: "post-past-entry", Method: http.MethodPost, Path: "/api/members/{id}/past-entries",
		Summary: "Post a line of the member's account from before Kilta", Tags: []string{"Ledger"}, DefaultStatus: http.StatusCreated,
		Description: "One line of the member's account from before Kilta took it over, as the system it comes from " +
			"kept it: a payment or a charge on its day, with no plan or period needed. It is posted against the " +
			"opening balances account, so it touches neither the bank nor income. Post a member's past entries " +
			"before their opening balance, which then posts only what they leave unexplained: after it, or on or " +
			"after the day bank payments credit members from, a past entry is 409. A past payment is linked to " +
			"the stored bank row for the same money, if there is one: the member's reference, the same amount, " +
			"booked (or with a value date) on the same day. Bank data imported later is linked the same way; " +
			"GET /api/past-payments/unmatched lists what was not. The same source and sourceId twice is a " +
			"duplicate and is not recorded again, even after the opening balance, so a migration can run again.",
	}, postPastEntry)

	huma.Register(api, huma.Operation{
		OperationID: "unmatched-past-payments", Method: http.MethodGet, Path: "/api/past-payments/unmatched",
		Summary: "Past payments and bank rows that were not linked", Tags: []string{"Ledger"},
		Description: "What linking past payments to stored bank rows left over, oldest first: past payments on days " +
			"the stored bank data covers that no row was linked to, and rows with a member's reference on days " +
			"the past entries cover that no past payment was linked to. Each is worth a look; none is " +
			"necessarily wrong. Board only.",
	}, unmatchedPast)

	huma.Register(api, huma.Operation{
		OperationID: "reverse-member-entry", Method: http.MethodPost, Path: "/api/members/{id}/entries/{entryId}/reverse",
		Summary: "Reverse an entry", Tags: []string{"Ledger"}, DefaultStatus: http.StatusCreated,
		Description: "Posts an entry that undoes one on the member's account, debits and credits swapped. " +
			"The original stays. Reversing a subscription's period waives it: accrual will not charge it again.",
	}, reverseEntry)

	huma.Register(api, huma.Operation{
		OperationID: "member-history", Method: http.MethodGet, Path: "/api/members/{id}/history",
		Summary: "Who changed what", Tags: []string{"Members"},
		Description: "Every change made to the member, oldest first, with who made it.",
	}, memberHistory)

	huma.Register(api, huma.Operation{
		OperationID: "find-reference", Method: http.MethodGet, Path: "/api/references/{reference}",
		Summary: "Whose payment reference this is", Tags: []string{"Members"},
		Description: "A member's reference, one they had before, or an invoice's own reference.",
	}, findReference)

	huma.Register(api, huma.Operation{
		OperationID: "accrue", Method: http.MethodPost, Path: "/api/accrue",
		Summary: "Post missing subscription charges", Tags: []string{"Ledger"},
		Description: "Posts every subscription charge that has fallen due by upTo (default today) and is not posted " +
			"yet, for every member. Safe to run any number of times. With dryRun, only says what it would post.",
	}, accrue)
}

// ------------------------------------------------------------------ errors

func ifMatch(header string) (int64, error) {
	h := strings.TrimSpace(header)
	if h == "" || h == "*" {
		return 0, nil
	}
	h = strings.Trim(strings.TrimPrefix(h, "W/"), `"`)
	v, err := strconv.ParseInt(h, 10, 64)
	if err != nil || v < 1 {
		return 0, huma.Error400BadRequest(`If-Match must be a quoted version, like "4"`)
	}
	return v, nil
}

func etag(version int64) string { return `"` + strconv.FormatInt(version, 10) + `"` }

// writeError turns labdb's errors into answers.
func writeError(err error) error {
	var invalid *labdb.Invalid
	var conflict *labdb.VersionConflictError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return huma.Error422UnprocessableEntity(invalid.Reason)
	case errors.As(err, &conflict):
		return huma.ErrorWithHeaders(
			huma.Error412PreconditionFailed("The member has changed since you read it. Read it again, check the change still makes sense, and retry.",
				&huma.ErrorDetail{Message: "current version", Location: "headers.If-Match", Value: conflict.Version}),
			http.Header{"ETag": {etag(conflict.Version)}})
	case errors.Is(err, labdb.ErrNoMember):
		return huma.Error404NotFound("no such member")
	case errors.Is(err, labdb.ErrConflict):
		return huma.Error409Conflict(strings.TrimPrefix(err.Error(), labdb.ErrConflict.Error()+": "))
	}
	return err
}

// change runs one change to a member and answers with the member in full.
func change(ctx context.Context, id int64, header, action string, detail any, fn func(q *labdb.Queries) (bool, error)) (*getMemberOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	version, err := ifMatch(header)
	if err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	_, err = labdb.ChangeMember(ctx, l.DB, id, labdb.Change{
		Actor: auth.FromContext(ctx).Actor(), Action: action, Detail: detail, IfVersion: version,
	}, fn)
	if err != nil {
		return nil, writeError(err)
	}
	return memberDetail(ctx, id)
}

// ------------------------------------------------------------------ create

// NewSubscription is a plan a new member starts with.
type NewSubscription struct {
	PlanRef
	StartsOn *date.Date `json:"startsOn,omitempty" format:"date" doc:"The first day it is charged on, at most the 28th of a month. Default the 1st of the month after joining (or after today, for an applicant)."`
	Note     string     `json:"note,omitempty" example:"locker 12"`
}

type createMemberInput struct {
	Body struct {
		ID               int64             `json:"id,omitempty" minimum:"1" maximum:"99989999" doc:"Keep this id, for a member brought over from another register: their payment reference is made from it, so standing orders keep working. 409 if taken. Default the next free id."`
		ReferenceAliases []string          `json:"referenceAliases,omitempty" maxItems:"10" doc:"Older references their payments may still carry (RF or Finnish domestic, check digits valid). 409 if another member has one."`
		FirstNames       string            `json:"firstNames,omitempty" doc:"A member needs first names, a last name, or both."`
		LastName         string            `json:"lastName,omitempty"`
		Nick             string            `json:"nick,omitempty"`
		Email            string            `json:"email,omitempty"`
		Phone            string            `json:"phone,omitempty"`
		Language         string            `json:"language,omitempty" enum:"fi,en" doc:"Default the lab's language."`
		Municipality     string            `json:"municipality,omitempty"`
		BirthYear        int64             `json:"birthYear,omitempty" minimum:"1900" maximum:"2100"`
		Notes            string            `json:"notes,omitempty"`
		Status           string            `json:"status,omitempty" enum:"active,applicant" default:"active"`
		JoinedOn         *date.Date        `json:"joinedOn,omitempty" format:"date" doc:"Default today. Not for an applicant."`
		Subscriptions    []NewSubscription `json:"subscriptions,omitempty" maxItems:"10" doc:"Plans to subscribe them to. Without any, the member is not charged until they subscribe to one."`
	}
}

type memberWritten struct {
	Status int
	ETag   string `header:"ETag"`
	Body   MemberDetail
}

func createMember(ctx context.Context, in *createMemberInput) (*memberWritten, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	b := in.Body
	m := labdb.NewMember{
		FirstNames: strings.TrimSpace(b.FirstNames), LastName: strings.TrimSpace(b.LastName),
		Nick: strings.TrimSpace(b.Nick), Email: strings.TrimSpace(b.Email), Phone: strings.TrimSpace(b.Phone),
		Language: b.Language, Municipality: strings.TrimSpace(b.Municipality), BirthYear: b.BirthYear,
		Notes: strings.TrimSpace(b.Notes), ID: b.ID, ReferenceAliases: b.ReferenceAliases,
	}
	feeFrom := l.Today()
	if b.Status == string(membership.Applicant) {
		if b.JoinedOn != nil {
			return nil, huma.Error422UnprocessableEntity("an applicant has not joined yet; leave joinedOn out")
		}
	} else {
		joined := l.Today()
		if b.JoinedOn != nil {
			joined = *b.JoinedOn
		}
		m.JoinedOn, feeFrom = &joined, joined
	}
	for _, s := range b.Subscriptions {
		planID, err := s.resolve(ctx, l)
		if err != nil {
			return nil, err
		}
		sub := labdb.NewSubscription{PlanID: planID, StartsOn: date.NextPeriod(feeFrom), Note: strings.TrimSpace(s.Note)}
		if s.StartsOn != nil {
			sub.StartsOn = *s.StartsOn
		}
		m.Subscriptions = append(m.Subscriptions, sub)
	}
	id, err := labdb.CreateMember(ctx, l.DB, m, labdb.Change{
		Actor: auth.FromContext(ctx).Actor(), Action: "create", Detail: b,
	})
	if err != nil {
		return nil, writeError(err)
	}
	out, err := memberDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	return &memberWritten{Status: http.StatusCreated, ETag: out.ETag, Body: out.Body}, nil
}

// ------------------------------------------------------------------ update

type updateMemberInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The version last read, as \"4\": refuse the change if the member has changed since."`
	Body    struct {
		FirstNames   Nullable[string]    `json:"firstNames,omitempty" required:"false"`
		LastName     Nullable[string]    `json:"lastName,omitempty" required:"false"`
		Nick         Nullable[string]    `json:"nick,omitempty" required:"false"`
		Email        Nullable[string]    `json:"email,omitempty" required:"false"`
		Phone        Nullable[string]    `json:"phone,omitempty" required:"false"`
		Language     Nullable[string]    `json:"language,omitempty" required:"false" doc:"fi or en; null for the lab's default."`
		Municipality Nullable[string]    `json:"municipality,omitempty" required:"false"`
		BirthYear    Nullable[int64]     `json:"birthYear,omitempty" required:"false"`
		JoinedOn     Nullable[date.Date] `json:"joinedOn,omitempty" required:"false" format:"date"`
		Notes        Nullable[string]    `json:"notes,omitempty" required:"false"`
	}
}

func updateMember(ctx context.Context, in *updateMemberInput) (*getMemberOutput, error) {
	b := in.Body
	if lang := b.Language.Value; lang != "" && !slices.Contains(i18n.Languages, i18n.Lang(lang)) {
		return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("language must be one of %v", i18n.Languages))
	}
	if j := b.JoinedOn.Value; j != "" {
		if _, err := date.Parse(string(j)); err != nil {
			return nil, huma.Error422UnprocessableEntity("joinedOn must be a date as YYYY-MM-DD")
		}
	}
	patch := labdb.DetailsPatch{
		FirstNames: b.FirstNames.ptr(), LastName: b.LastName.ptr(), Nick: b.Nick.ptr(), Email: b.Email.ptr(),
		Phone: b.Phone.ptr(), Language: b.Language.ptr(), Municipality: b.Municipality.ptr(),
		BirthYear: b.BirthYear.ptr(), JoinedOn: b.JoinedOn.ptr(), Notes: b.Notes.ptr(),
	}
	detail := map[string]any{}
	return change(ctx, in.ID, in.IfMatch, "update", detail, func(q *labdb.Queries) (bool, error) {
		changed, err := labdb.UpdateDetails(ctx, q, in.ID, patch)
		for _, f := range changed {
			detail[f] = fieldValue(patch, f)
		}
		return len(changed) > 0, err
	})
}

// fieldValue is what a field was changed to, for the history: nil if cleared.
func fieldValue(p labdb.DetailsPatch, field string) any {
	var v any
	switch field {
	case "firstNames":
		v = *p.FirstNames
	case "lastName":
		v = *p.LastName
	case "nick":
		v = *p.Nick
	case "email":
		v = *p.Email
	case "phone":
		v = *p.Phone
	case "language":
		v = *p.Language
	case "municipality":
		v = *p.Municipality
	case "notes":
		v = *p.Notes
	case "birthYear":
		if *p.BirthYear != 0 {
			return *p.BirthYear
		}
		return nil
	case "joinedOn":
		v = string(*p.JoinedOn)
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return nil
	}
	return v
}

// ------------------------------------------------------------------ status

type setStatusInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match"`
	Body    struct {
		Status membership.Status `json:"status" enum:"active,paused,unpaid,former"`
		On     *date.Date        `json:"on,omitempty" format:"date" doc:"When the membership starts or ends. Default today."`
	}
}

func setStatus(ctx context.Context, in *setStatusInput) (*getMemberOutput, error) {
	on := lab.FromContext(ctx).Today()
	if in.Body.On != nil {
		on = *in.Body.On
	}
	return change(ctx, in.ID, in.IfMatch, "status", in.Body, func(q *labdb.Queries) (bool, error) {
		plan, err := labdb.SetStatus(ctx, q, in.ID, in.Body.Status, on, in.Body.On != nil)
		return plan.Changed(), err
	})
}

// ------------------------------------------------------------------ ledger

const (
	kindPayment    = "payment"
	kindAdjustment = "adjustment"
)

type postEntryInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Kind         string     `json:"kind,omitempty" enum:"payment,adjustment" doc:"Required, except on /payments."`
		AmountCents  int64      `json:"amountCents" doc:"A payment is positive. An adjustment is from the member's side: positive is in their favour."`
		Date         *date.Date `json:"date,omitempty" format:"date" doc:"Default today."`
		Description  string     `json:"description,omitempty" doc:"Required for an adjustment."`
		Source       string     `json:"source,omitempty" example:"epassi" doc:"Where it came from: holvi, epassi, cash."`
		SourceID     string     `json:"sourceId,omitempty" doc:"That system's own id for it. The same source and id twice is a duplicate."`
		Reference    string     `json:"reference,omitempty" doc:"A payment's reference. An invoice's own reference credits that invoice."`
		InvoiceID    int64      `json:"invoiceId,omitempty" doc:"The member's invoice a payment pays."`
		Counterparty string     `json:"counterparty,omitempty"`
		Message      string     `json:"message,omitempty"`
		AccountCode  string     `json:"accountCode,omitempty" doc:"A payment: the asset account the money came into (default the bank). An adjustment: the other side (default membership income)."`
	}
}

type entryResult struct {
	Status string `json:"status" enum:"recorded,duplicate,explained" doc:"explained: an opening balance the past entries already add up to, so nothing was posted."`
	// Zero for a duplicate.
	EntryID      int64 `json:"entryId,omitempty" doc:"The journal entry; for a payment, the receipt number."`
	InvoiceID    int64 `json:"invoiceId,omitempty" doc:"The invoice a payment was credited to."`
	BalanceCents int64 `json:"balanceCents"`
}

type postEntryOutput struct {
	Status int
	Body   entryResult
}

func postEntry(forced string) func(context.Context, *postEntryInput) (*postEntryOutput, error) {
	return func(ctx context.Context, in *postEntryInput) (*postEntryOutput, error) {
		if err := requireBoard(ctx); err != nil {
			return nil, err
		}
		l := lab.FromContext(ctx)
		b := in.Body
		kind := b.Kind
		if forced != "" {
			kind = forced
		}
		on := l.Today()
		if b.Date != nil {
			on = *b.Date
		}
		account, err := accountByCode(ctx, l, b.AccountCode)
		if err != nil {
			return nil, err
		}
		if (b.Source == "") != (b.SourceID == "") {
			return nil, huma.Error422UnprocessableEntity("source and sourceId go together")
		}
		if b.Source == finance.RegistrySource {
			return nil, huma.Error422UnprocessableEntity("source " + finance.RegistrySource + " is for opening balances: POST /api/members/{id}/opening-balance")
		}
		actor := auth.FromContext(ctx).Actor()
		res := entryResult{Status: "duplicate"}
		detail := map[string]any{"kind": kind, "amountCents": b.AmountCents, "date": on}
		for k, v := range map[string]string{"description": b.Description, "source": b.Source, "sourceId": b.SourceID, "reference": b.Reference} {
			if v != "" {
				detail[k] = v
			}
		}

		var fn func(q *labdb.Queries) (bool, error)
		switch kind {
		case kindPayment:
			if b.AmountCents <= 0 {
				return nil, huma.Error422UnprocessableEntity("a payment must be positive; use an adjustment for a refund")
			}
			if account != nil && account.Type != "asset" {
				return nil, huma.Error422UnprocessableEntity("money comes into an asset account, not " + account.Code)
			}
			fn = func(q *labdb.Queries) (bool, error) {
				p := labdb.Payment{
					Date: on, Amount: money.Cents(b.AmountCents), Source: b.Source, SourceID: b.SourceID,
					Reference: b.Reference, Counterparty: b.Counterparty, Message: b.Message,
					MemberID: in.ID, InvoiceID: b.InvoiceID, Description: b.Description, CreatedBy: actor,
				}
				if account != nil {
					p.AccountID = account.ID
				}
				if b.InvoiceID != 0 {
					inv, err := q.GetInvoice(ctx, b.InvoiceID)
					if errors.Is(err, sql.ErrNoRows) || (err == nil && inv.MemberID != in.ID) {
						return false, &labdb.Invalid{Reason: fmt.Sprintf("the member has no invoice %d", b.InvoiceID)}
					} else if err != nil {
						return false, err
					}
				}
				r, err := labdb.PostPayment(ctx, q, p)
				res.EntryID, res.InvoiceID = r.EntryID, r.InvoiceID
				if r.InvoiceID != 0 {
					detail["invoiceId"] = r.InvoiceID
				}
				detail["entryId"] = r.EntryID
				return r.Posted, err
			}
		case kindAdjustment:
			if b.AmountCents == 0 {
				return nil, huma.Error422UnprocessableEntity("an adjustment cannot be zero")
			}
			fn = func(q *labdb.Queries) (bool, error) {
				a := labdb.Adjustment{
					Date: on, Amount: money.Cents(b.AmountCents), Description: strings.TrimSpace(b.Description),
					Source: b.Source, SourceID: b.SourceID, CreatedBy: actor,
				}
				if account != nil {
					a.AccountID = account.ID
					detail["accountCode"] = account.Code
				}
				id, posted, err := labdb.PostAdjustment(ctx, q, in.ID, a)
				res.EntryID = id
				detail["entryId"] = id
				return posted, err
			}
		default:
			return nil, huma.Error422UnprocessableEntity("kind must be payment or adjustment")
		}

		posted, err := labdb.ChangeMember(ctx, l.DB, in.ID, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true}, fn)
		if err != nil {
			return nil, writeError(err)
		}
		out := &postEntryOutput{Status: http.StatusOK}
		if posted {
			res.Status, out.Status = "recorded", http.StatusCreated
		} else {
			res.EntryID, res.InvoiceID = 0, 0
		}
		if res.BalanceCents, err = balanceOf(ctx, l, in.ID); err != nil {
			return nil, err
		}
		out.Body = res
		return out, nil
	}
}

type openingBalanceInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Date         date.Date `json:"date" format:"date" doc:"The day it is the balance on: it counts every fee and payment up to and including it."`
		BalanceCents int64     `json:"balanceCents" doc:"From the member's side, as balanceCents on the member: negative is what they owe, positive is paid in advance."`
		Description  string    `json:"description,omitempty" doc:"Default \"Alkusaldo\" or \"Opening balance\", in the lab's language."`
	}
}

func postOpeningBalance(ctx context.Context, in *openingBalanceInput) (*postEntryOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	if _, err := date.Parse(string(in.Body.Date)); err != nil {
		return nil, huma.Error422UnprocessableEntity("date: not a day: " + string(in.Body.Date))
	}
	l := lab.FromContext(ctx)
	actor := auth.FromContext(ctx).Actor()
	var res entryResult
	detail := map[string]any{"kind": "opening-balance", "balanceCents": in.Body.BalanceCents, "date": in.Body.Date}
	posted, err := labdb.ChangeMember(ctx, l.DB, in.ID, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true}, func(q *labdb.Queries) (bool, error) {
		id, err := finance.PostOpeningBalance(ctx, q, finance.OpeningBalance{
			MemberID: in.ID, On: in.Body.Date, Balance: money.Cents(in.Body.BalanceCents),
			Description: strings.TrimSpace(in.Body.Description), By: actor, Language: l.DefaultLanguage,
		})
		res.EntryID = id
		detail["entryId"] = id
		return err == nil && id != 0, err
	})
	if err != nil {
		return nil, writeError(err)
	}
	out := &postEntryOutput{Status: http.StatusCreated}
	res.Status = "recorded"
	if !posted {
		res.Status, out.Status = "explained", http.StatusOK
	}
	if res.BalanceCents, err = balanceOf(ctx, l, in.ID); err != nil {
		return nil, err
	}
	out.Body = res
	return out, nil
}

type pastEntryInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Date        date.Date `json:"date" format:"date"`
		AmountCents int64     `json:"amountCents" doc:"From the member's side, as on their statement: positive is a payment, negative a charge. Not zero."`
		Description string    `json:"description,omitempty" doc:"As the system it comes from has it. Default \"Maksu\" or \"Payment\" for a payment, \"Veloitus\" or \"Charge\" for a charge, in the lab's language."`
		Source      string    `json:"source,omitempty" example:"jasenrekisteri" doc:"The system it comes from."`
		SourceID    string    `json:"sourceId,omitempty" doc:"That system's own id for it. The same source and id twice is a duplicate."`
	}
}

type pastEntryResult struct {
	Status            string `json:"status" enum:"recorded,duplicate"`
	EntryID           int64  `json:"entryId,omitempty" doc:"The journal entry. Zero for a duplicate."`
	BankTransactionID int64  `json:"bankTransactionId,omitempty" doc:"The stored bank row a past payment was linked to, if any."`
	BalanceCents      int64  `json:"balanceCents"`
}

type pastEntryOutput struct {
	Status int
	Body   pastEntryResult
}

func postPastEntry(ctx context.Context, in *pastEntryInput) (*pastEntryOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	b := in.Body
	if _, err := date.Parse(string(b.Date)); err != nil {
		return nil, huma.Error422UnprocessableEntity("date: not a day: " + string(b.Date))
	}
	if (b.Source == "") != (b.SourceID == "") {
		return nil, huma.Error422UnprocessableEntity("source and sourceId go together")
	}
	l := lab.FromContext(ctx)
	actor := auth.FromContext(ctx).Actor()
	res := pastEntryResult{Status: "duplicate"}
	detail := map[string]any{"kind": "past", "amountCents": b.AmountCents, "date": b.Date}
	for k, v := range map[string]string{"description": b.Description, "source": b.Source, "sourceId": b.SourceID} {
		if v != "" {
			detail[k] = v
		}
	}
	posted, err := labdb.ChangeMember(ctx, l.DB, in.ID, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true}, func(q *labdb.Queries) (bool, error) {
		r, err := finance.PostPastEntry(ctx, q, finance.PastEntry{
			MemberID: in.ID, On: b.Date, Amount: money.Cents(b.AmountCents), Description: strings.TrimSpace(b.Description),
			Source: b.Source, SourceID: b.SourceID, By: actor, Language: l.DefaultLanguage,
		})
		res.EntryID, res.BankTransactionID = r.EntryID, r.BankTransactionID
		detail["entryId"] = r.EntryID
		return r.Posted, err
	})
	if err != nil {
		return nil, writeError(err)
	}
	out := &pastEntryOutput{Status: http.StatusOK}
	if posted {
		res.Status, out.Status = "recorded", http.StatusCreated
	}
	if res.BalanceCents, err = balanceOf(ctx, l, in.ID); err != nil {
		return nil, err
	}
	out.Body = res
	return out, nil
}

type unmatchedPastOutput struct {
	Body finance.Unmatched
}

func unmatchedPast(ctx context.Context, _ *struct{}) (*unmatchedPastOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	u, err := finance.UnmatchedPast(ctx, lab.FromContext(ctx).Q)
	if err != nil {
		return nil, err
	}
	return &unmatchedPastOutput{Body: u}, nil
}

// accountByCode finds one of the lab's accounts by its code; nil for "".
func accountByCode(ctx context.Context, l *lab.Lab, code string) (*labdb.Account, error) {
	if code == "" {
		return nil, nil
	}
	a, err := l.Q.AccountByCode(ctx, code)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, huma.Error422UnprocessableEntity("the lab has no account " + code)
	}
	if err != nil {
		return nil, err
	}
	if a.Archived == 1 {
		return nil, huma.Error422UnprocessableEntity("account " + code + " is archived")
	}
	if a.Role.String == ledger.Receivables {
		return nil, huma.Error422UnprocessableEntity("member receivables is the member's side of every entry")
	}
	if a.Role.String == ledger.OpeningBalances {
		return nil, huma.Error422UnprocessableEntity("account " + code + " takes only opening balances and past entries: POST /api/members/{id}/opening-balance or /past-entries")
	}
	return &a, nil
}

func balanceOf(ctx context.Context, l *lab.Lab, memberID int64) (int64, error) {
	acc, err := labdb.LoadMemberAccount(ctx, l.Q, memberID)
	return int64(acc.Balance), err
}

type reverseEntryInput struct {
	ID      int64 `path:"id" minimum:"1"`
	EntryID int64 `path:"entryId" minimum:"1"`
	Body    struct {
		Date        *date.Date `json:"date,omitempty" format:"date" doc:"The reversing entry's date. Default today."`
		Description string     `json:"description,omitempty" doc:"Why. Default \"Reversal of entry N\"."`
	}
}

type reverseEntryOutput struct {
	Body struct {
		EntryID      int64 `json:"entryId" doc:"The reversing entry."`
		Reverses     int64 `json:"reverses"`
		BalanceCents int64 `json:"balanceCents"`
	}
}

func reverseEntry(ctx context.Context, in *reverseEntryInput) (*reverseEntryOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	on := l.Today()
	if in.Body.Date != nil {
		on = *in.Body.Date
	}
	actor := auth.FromContext(ctx).Actor()
	out := &reverseEntryOutput{}
	detail := map[string]any{"entryId": in.EntryID, "date": on}
	if d := strings.TrimSpace(in.Body.Description); d != "" {
		detail["description"] = d
	}
	_, err := labdb.ChangeMember(ctx, l.DB, in.ID, labdb.Change{Actor: actor, Action: "reverse", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			id, err := labdb.ReverseMemberEntry(ctx, q, in.ID, in.EntryID, on, strings.TrimSpace(in.Body.Description), actor)
			out.Body.EntryID = id
			detail["reversalId"] = id
			return err == nil, err
		})
	if err != nil {
		return nil, writeError(err)
	}
	out.Body.Reverses = in.EntryID
	if out.Body.BalanceCents, err = balanceOf(ctx, l, in.ID); err != nil {
		return nil, err
	}
	return out, nil
}

// ----------------------------------------------------------------- reading

// HistoryEntry is one change made to a member.
type HistoryEntry struct {
	At     string `json:"at" format:"date-time"`
	Actor  string `json:"actor"`
	Action string `json:"action" doc:"create, update, status, subscribe, end_subscription, switch_plan, reduced_rate, end_reduced_rate, entry or reverse."`
	Detail any    `json:"detail,omitempty" doc:"What was asked for, in the request's own terms."`
}

type historyOutput struct {
	Body struct {
		Changes []HistoryEntry `json:"changes"`
	}
}

func memberHistory(ctx context.Context, in *getMemberInput) (*historyOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	if _, err := l.Q.GetMember(ctx, in.ID); errors.Is(err, sql.ErrNoRows) {
		return nil, huma.Error404NotFound("no such member")
	} else if err != nil {
		return nil, err
	}
	rows, err := l.Q.MemberHistory(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	out := &historyOutput{}
	out.Body.Changes = make([]HistoryEntry, len(rows))
	for i, r := range rows {
		h := HistoryEntry{At: r.ChangedAt.Format("2006-01-02T15:04:05Z"), Actor: r.Actor, Action: r.Action}
		if r.Detail.Valid {
			json.Unmarshal([]byte(r.Detail.String), &h.Detail)
		}
		out.Body.Changes[i] = h
	}
	return out, nil
}

type findReferenceInput struct {
	Reference string `path:"reference" example:"RF20100010"`
}

type findReferenceOutput struct {
	Body struct {
		MemberID  int64  `json:"memberId"`
		Reference string `json:"reference" doc:"The member's own reference now."`
		Name      string `json:"name"`
		InvoiceID int64  `json:"invoiceId,omitempty" doc:"When it is an invoice's own reference."`
	}
}

func findReference(ctx context.Context, in *findReferenceInput) (*findReferenceOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	ref := sql.NullString{String: reference.Normalise(in.Reference), Valid: true}
	out := &findReferenceOutput{}
	if inv, err := l.Q.InvoiceByReference(ctx, ref); err == nil {
		out.Body.MemberID, out.Body.InvoiceID = inv.MemberID, inv.ID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	} else if id, err := l.Q.MemberByReference(ctx, ref); err == nil {
		out.Body.MemberID = id
	} else if errors.Is(err, sql.ErrNoRows) {
		return nil, huma.Error404NotFound("nobody has that reference")
	} else {
		return nil, err
	}
	m, err := l.Q.GetMember(ctx, out.Body.MemberID)
	if err != nil {
		return nil, err
	}
	out.Body.Reference, out.Body.Name = m.Reference.String, labdb.DisplayName(m.FirstNames, m.LastName)
	return out, nil
}

// ----------------------------------------------------------------- accrual

type accrueInput struct {
	Body *struct {
		UpTo   *date.Date `json:"upTo,omitempty" format:"date" doc:"Post what falls due up to and including this day. Default today; never later."`
		DryRun bool       `json:"dryRun,omitempty" doc:"Only say what would be posted."`
	}
}

// AccruedCharge is one period of one subscription.
type AccruedCharge struct {
	SubscriptionID int64     `json:"subscriptionId"`
	Name           string    `json:"name" doc:"The plan's name."`
	Period         date.Date `json:"period" format:"date"`
	AmountCents    int64     `json:"amountCents"`
}

// MemberAccrual is what one member was charged.
type MemberAccrual struct {
	MemberID int64           `json:"memberId"`
	Name     string          `json:"name"`
	Charges  []AccruedCharge `json:"charges"`
}

type accrueOutput struct {
	Body struct {
		UpTo    date.Date       `json:"upTo" format:"date"`
		DryRun  bool            `json:"dryRun"`
		Posted  int             `json:"posted" doc:"How many charges were posted, or would be."`
		Members []MemberAccrual `json:"members"`
	}
}

func accrue(ctx context.Context, in *accrueInput) (*accrueOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	upTo, dry := l.Today(), false
	if in.Body != nil {
		dry = in.Body.DryRun
		if in.Body.UpTo != nil {
			if *in.Body.UpTo > upTo {
				return nil, huma.Error422UnprocessableEntity("charges are posted when they fall due; upTo cannot be after today (" + string(upTo) + ")")
			}
			upTo = *in.Body.UpTo
		}
	}
	res, err := labdb.AccrueAll(ctx, l.DB, upTo, "accrual: "+auth.FromContext(ctx).Actor(), dry)
	if err != nil {
		return nil, err
	}
	out := &accrueOutput{}
	out.Body.UpTo, out.Body.DryRun, out.Body.Posted = res.UpTo, res.DryRun, res.Posted
	out.Body.Members = AccrualMembers(res)
	return out, nil
}

// AccrualMembers is an accrual run in the API's shape.
func AccrualMembers(res labdb.AccrualResult) []MemberAccrual {
	out := make([]MemberAccrual, len(res.Members))
	for i, m := range res.Members {
		out[i] = MemberAccrual{MemberID: m.MemberID, Name: m.Name, Charges: make([]AccruedCharge, len(m.Charges))}
		for j, c := range m.Charges {
			out[i].Charges[j] = AccruedCharge{SubscriptionID: c.SubscriptionID, Name: c.Name, Period: c.Period, AmountCents: int64(c.Amount)}
		}
	}
	return out
}
