// Package api is the JSON API. Its OpenAPI description is generated from the
// types and operations here and served at /api/openapi.json; there is no
// hand-written spec to keep in step.
//
// Money is always integer cents. Negative balances mean the member owes the lab.
package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/membership"
)

// Member is a member as the list shows them.
type Member struct {
	ID              int64             `json:"id"`
	Reference       string            `json:"reference" doc:"Payment reference, fixed for life." example:"RF20100010"`
	FirstNames      string            `json:"firstNames,omitempty" doc:"A member has first names, a last name, or both."`
	LastName        string            `json:"lastName,omitempty"`
	Nick            string            `json:"nick,omitempty"`
	Status          membership.Status `json:"status" enum:"active,paused,unpaid,former,applicant"`
	BalanceCents    int64             `json:"balanceCents" doc:"Credits minus debits on the member's account. Negative means the member owes the lab."`
	MonthlyFeeCents int64             `json:"monthlyFeeCents" doc:"What the member's subscriptions come to per month today: a yearly 120.00 counts as 10.00."`
}

// Subscription is a member's subscription to one of the lab's plans.
type Subscription struct {
	ID          int64      `json:"id"`
	PlanID      int64      `json:"planId"`
	Plan        string     `json:"plan" example:"Membership" doc:"The plan's name."`
	EveryMonths int64      `json:"everyMonths" minimum:"1" doc:"1 for monthly, 12 for yearly: the plan's."`
	AmountCents int64      `json:"amountCents" minimum:"0" doc:"What the member pays for it per period today (or when it starts): the plan's price, or its reduced price if they are on a reduced rate."`
	StartsOn    date.Date  `json:"startsOn" format:"date" doc:"The first charge falls on this day, the rest every everyMonths months after it."`
	EndsOn      *date.Date `json:"endsOn,omitempty" format:"date" doc:"Its last day: no charge falls after it, and the plan's capabilities end with it."`
	Note        string     `json:"note,omitempty"`
}

// ReducedRate is a span during which the member pays plans' reduced prices.
type ReducedRate struct {
	ID        int64      `json:"id"`
	StartedOn date.Date  `json:"startedOn" format:"date"`
	EndedOn   *date.Date `json:"endedOn,omitempty" format:"date" doc:"Its last day; absent while it runs."`
	Reason    string     `json:"reason,omitempty" example:"student"`
}

// StatementLine is one line of a member's account: a debit (a charge) or a
// credit (a payment, a credit note) on their receivable.
type StatementLine struct {
	EntryID        int64      `json:"entryId" doc:"The journal entry. For a payment, also the receipt number."`
	Date           date.Date  `json:"date" format:"date"`
	Description    string     `json:"description"`
	DebitCents     int64      `json:"debitCents" doc:"Adds to what the member owes."`
	CreditCents    int64      `json:"creditCents" doc:"Takes from what the member owes."`
	InvoiceID      int64      `json:"invoiceId,omitempty" doc:"The invoice this line belongs to, if any."`
	SubscriptionID int64      `json:"subscriptionId,omitempty" doc:"The subscription this is a period of."`
	Period         *date.Date `json:"period,omitempty" format:"date" doc:"The day this period of the subscription fell on."`
}

// Invoice is an invoice to the member.
type Invoice struct {
	ID         int64     `json:"id"`
	IssuedOn   date.Date `json:"issuedOn" format:"date"`
	DueOn      date.Date `json:"dueOn" format:"date"`
	Reference  string    `json:"reference,omitempty" doc:"The invoice's own payment reference. Absent when it is paid with the member's reference."`
	TotalCents int64     `json:"totalCents"`
	OpenCents  int64     `json:"openCents" doc:"What is left to pay after the member's payments are allocated to their debts, oldest first. Zero when paid."`
}

// MemberDetail is a member with their ledger.
type MemberDetail struct {
	Member
	Email         string          `json:"email,omitempty"`
	Language      string          `json:"language,omitempty" doc:"Absent when the member uses the lab's default."`
	JoinedOn      *date.Date      `json:"joinedOn,omitempty" format:"date" doc:"Absent for an applicant."`
	Version       int64           `json:"version" doc:"Raised by every change, for If-Match."`
	Subscriptions []Subscription  `json:"subscriptions"`
	ReducedRates  []ReducedRate   `json:"reducedRates"`
	Invoices      []Invoice       `json:"invoices"`
	Statement     []StatementLine `json:"statement" doc:"The member's account, oldest first."`
	MemberDetailMore
	// Door access
	Credentials  []Credential      `json:"credentials"`
	Capabilities []CapabilityGrant `json:"capabilities"`
}

// Register adds the operations to api.
func Register(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-members",
		Method:      http.MethodGet,
		Path:        "/api/members",
		Summary:     "List members",
		Description: "Every member of the lab with their balance. Board only.",
		Tags:        []string{"Members"},
	}, listMembers)

	huma.Register(api, huma.Operation{
		OperationID: "get-member",
		Method:      http.MethodGet,
		Path:        "/api/members/{id}",
		Summary:     "Get a member",
		Description: "A member and their whole ledger. The board may read anyone; a member may read themselves.",
		Tags:        []string{"Members"},
	}, getMember)

	registerChanges(api)
	registerPlans(api)
	registerAccess(api)
	registerBank(api)
	registerSignIn(api)
}

type listMembersOutput struct {
	Body struct {
		Members []Member `json:"members"`
	}
}

func listMembers(ctx context.Context, _ *struct{}) (*listMembersOutput, error) {
	if err := requireBoard(ctx); err != nil {
		return nil, err
	}
	l := lab.FromContext(ctx)
	rows, err := l.Q.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	fees, err := labdb.MonthlyFeeByMember(ctx, l.Q, l.Today())
	if err != nil {
		return nil, err
	}
	status, err := labdb.StatusByMember(ctx, l.Q)
	if err != nil {
		return nil, err
	}
	out := &listMembersOutput{}
	out.Body.Members = make([]Member, len(rows))
	for i, r := range rows {
		s, ok := status[r.ID]
		if !ok {
			s = membership.Applicant
		}
		out.Body.Members[i] = Member{
			ID: r.ID, Reference: r.Reference.String, FirstNames: r.FirstNames.String, LastName: r.LastName.String,
			Nick: r.Nick.String, Status: s, BalanceCents: int64(r.BalanceCents), MonthlyFeeCents: int64(fees[r.ID]),
		}
	}
	return out, nil
}

type getMemberInput struct {
	ID int64 `path:"id" minimum:"1"`
}

type getMemberOutput struct {
	ETag string `header:"ETag"`
	Body MemberDetail
}

func getMember(ctx context.Context, in *getMemberInput) (*getMemberOutput, error) {
	if v := auth.FromContext(ctx); !v.MaySee(in.ID) {
		return nil, denied(v)
	}
	return memberDetail(ctx, in.ID)
}

// memberDetail reads a member in full, as GET /api/members/{id} and every
// write answer.
func memberDetail(ctx context.Context, id int64) (*getMemberOutput, error) {
	l := lab.FromContext(ctx)
	m, err := l.Q.GetMember(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, huma.Error404NotFound("no such member")
	}
	if err != nil {
		return nil, err
	}
	intervals, err := labdb.Intervals(ctx, l.Q, id)
	if err != nil {
		return nil, err
	}
	account, err := labdb.LoadMemberAccount(ctx, l.Q, id)
	if err != nil {
		return nil, err
	}
	lines, invoices := account.Lines, account.Invoices

	d := MemberDetail{
		Member: Member{
			ID: m.ID, Reference: m.Reference.String, FirstNames: m.FirstNames.String, LastName: m.LastName.String,
			Nick: m.Nick.String, Status: membership.StatusOf(intervals),
		},
		Email: m.Email.String, Language: m.Language.String, JoinedOn: m.JoinedOn, Version: m.Version,
		Statement: make([]StatementLine, len(lines)),
		Invoices:  make([]Invoice, len(invoices)),
	}
	for i, e := range lines {
		d.BalanceCents += int64(e.CreditCents - e.DebitCents)
		description := e.LineDescription.String
		if description == "" {
			description = e.Description
		}
		d.Statement[i] = StatementLine{
			EntryID: e.EntryID, Date: e.EntryDate, Description: description,
			DebitCents: int64(e.DebitCents), CreditCents: int64(e.CreditCents),
			InvoiceID: e.InvoiceID.Int64, SubscriptionID: e.SubscriptionID.Int64, Period: e.Period,
		}
	}
	for i, inv := range invoices {
		d.Invoices[i] = Invoice{
			ID: inv.ID, IssuedOn: inv.IssuedOn, DueOn: inv.DueOn, Reference: inv.Reference.String,
			TotalCents: int64(inv.TotalCents), OpenCents: int64(inv.Open),
		}
	}
	subs, recurring, err := labdb.RecurringOfMember(ctx, l.Q, id)
	if err != nil {
		return nil, err
	}
	today := l.Today()
	d.Subscriptions = make([]Subscription, len(subs))
	for i, s := range subs {
		d.Subscriptions[i] = Subscription{
			ID: s.ID, PlanID: s.PlanID, Plan: s.Name, EveryMonths: s.EveryMonths,
			AmountCents: int64(recurring[i].AmountOn(max(today, s.StartsOn))),
			StartsOn:    s.StartsOn, EndsOn: s.EndsOn, Note: s.Note.String,
		}
	}
	rates, err := l.Q.ReducedRatesOfMember(ctx, id)
	if err != nil {
		return nil, err
	}
	d.ReducedRates = make([]ReducedRate, len(rates))
	for i, r := range rates {
		d.ReducedRates[i] = ReducedRate{ID: r.ID, StartedOn: r.StartedOn, EndedOn: r.EndedOn, Reason: r.Reason.String}
	}
	d.MonthlyFeeCents = int64(membership.MonthlyFee(recurring, today))
	if d.MemberDetailMore, err = moreDetail(ctx, l, m, intervals); err != nil {
		return nil, err
	}
	if d.Credentials, d.Capabilities, err = memberAccess(ctx, l.Q, id); err != nil {
		return nil, err
	}
	return &getMemberOutput{ETag: `"` + strconv.FormatInt(m.Version, 10) + `"`, Body: d}, nil
}

func requireBoard(ctx context.Context) error {
	if v := auth.FromContext(ctx); v == nil || !v.Board {
		return denied(v)
	}
	return nil
}

func denied(v *auth.Viewer) error {
	if v == nil {
		return huma.Error401Unauthorized("sign in first")
	}
	return huma.Error403Forbidden("not allowed")
}
