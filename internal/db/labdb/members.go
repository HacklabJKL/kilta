package labdb

// Operations that take more than one query. Everything else is called
// directly on the generated Queries.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// NewMember is what it takes to add a member. Only a name is required;
// which other details a lab asks for is the lab's business.
type NewMember struct {
	// The id to keep, for a member brought over from a register whose
	// references were made from it the same way (see reference.ForMember).
	// Zero to take the next one.
	ID           int64
	FirstNames   string
	LastName     string
	Nick         string
	Email        string
	Phone        string
	Language     string // empty for the lab's default
	Municipality string
	BirthYear    int64 // zero if not known
	Notes        string
	// Nil for an applicant, who is not a member yet and is never charged.
	JoinedOn *date.Date
	// The payment reference, for members brought over from another system
	// whose standing orders already use one. Empty to make one from the id.
	Reference string
	// Older references the member's payments may still carry, kept as
	// aliases so those payments still find them.
	ReferenceAliases []string
	// Plans to subscribe them to, such as the membership.
	Subscriptions []NewSubscription
}

// ErrNoName means a member was given neither first names nor a last name.
var ErrNoName = errors.New("a member needs a first or a last name")

// AddMember creates a member with their reference, first membership interval
// and subscriptions, all in one transaction.
func AddMember(ctx context.Context, db *sql.DB, m NewMember) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := addMember(ctx, New(tx), m)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func addMember(ctx context.Context, q *Queries, m NewMember) (int64, error) {
	if m.FirstNames == "" && m.LastName == "" {
		return 0, ErrNoName
	}
	if m.ID != 0 {
		if m.ID < 1 || m.ID > MaxMemberID {
			return 0, invalid("member id %d is out of range (1 to %d)", m.ID, MaxMemberID)
		}
		taken, err := q.MemberIDTaken(ctx, m.ID)
		if err != nil {
			return 0, err
		}
		if taken != 0 {
			return 0, fmt.Errorf("%w: member id %d is taken", ErrConflict, m.ID)
		}
	}
	aliases := make([]string, 0, len(m.ReferenceAliases))
	for _, raw := range m.ReferenceAliases {
		a := reference.Normalise(raw)
		if !reference.ValidAny(a) {
			return 0, invalid("%q is not a valid payment reference", raw)
		}
		if reference.IsInvoiceRange(a) {
			return 0, invalid("%q is in the range Kilta uses for invoice references", raw)
		}
		if !slices.Contains(aliases, a) {
			aliases = append(aliases, a)
		}
	}
	id, err := q.CreateMember(ctx, CreateMemberParams{
		ID:           optionalID(m.ID),
		FirstNames:   optional(m.FirstNames),
		LastName:     optional(m.LastName),
		Nick:         optional(m.Nick),
		Email:        optional(m.Email),
		Phone:        optional(m.Phone),
		Language:     optional(m.Language),
		Municipality: optional(m.Municipality),
		BirthYear:    optionalID(m.BirthYear),
		JoinedOn:     m.JoinedOn,
		Notes:        optional(m.Notes),
	})
	if err != nil {
		return 0, err
	}
	ref := m.Reference
	if ref == "" {
		ref = reference.ForMember(id)
	}
	ref = reference.Normalise(ref)
	if err := claimReference(ctx, q, ref, id); err != nil {
		return 0, err
	}
	if err := q.SetMemberReference(ctx, SetMemberReferenceParams{
		Reference: optional(ref), ID: id,
	}); err != nil {
		return 0, err
	}
	for _, a := range aliases {
		if a == ref {
			continue
		}
		if err := claimReference(ctx, q, a, id); err != nil {
			return 0, err
		}
		if err := q.AddReferenceAlias(ctx, AddReferenceAliasParams{MemberID: id, Value: a}); err != nil {
			return 0, err
		}
	}
	if m.JoinedOn != nil {
		if err := q.AddInterval(ctx, AddIntervalParams{
			MemberID: id, StartedOn: *m.JoinedOn, Reason: optional(membership.ReasonJoined),
		}); err != nil {
			return 0, err
		}
	}
	for _, sub := range m.Subscriptions {
		if _, err := Subscribe(ctx, q, id, sub); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// MaxChargeDay is the latest day of the month a subscription can be charged on.
const MaxChargeDay = 28

// MaxMemberID is the highest member id a reference can be made from without
// looking like an invoice's (see reference.ForInvoice).
const MaxMemberID = 99_989_999

// claimReference refuses a reference someone other than memberID already
// has, as their own or as an alias, so a payment never finds two members.
func claimReference(ctx context.Context, q *Queries, ref string, memberID int64) error {
	holder, err := q.ReferenceHolder(ctx, optional(ref))
	if err != nil {
		return err
	}
	if holder != 0 && holder != memberID {
		return fmt.Errorf("%w: reference %s belongs to member %d", ErrConflict, ref, holder)
	}
	return nil
}

// Accrue posts every missing charge of one member's subscriptions up to and
// including upTo, and returns how many it posted. Safe to run any number of
// times.
func Accrue(ctx context.Context, db *sql.DB, memberID int64, upTo date.Date, actor string) (int, error) {
	posted, err := accrueMember(ctx, db, memberID, upTo, actor, false)
	return len(posted), err
}

// AccruedCharge is one period of a subscription that accrual posted, or
// would post.
type AccruedCharge struct {
	SubscriptionID int64
	Name           string
	Period         date.Date
	Amount         money.Cents // positive: what the member is charged
}

// accrueMember posts a member's missing charges up to upTo, or with dryRun
// only works out which they are, and returns them. Each period costs its
// plan's price on its day, reduced if the member was on a reduced rate then.
func accrueMember(ctx context.Context, db *sql.DB, memberID int64, upTo date.Date, actor string, dryRun bool) ([]AccruedCharge, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	q := New(tx)

	intervals, err := Intervals(ctx, q, memberID)
	if err != nil {
		return nil, err
	}
	subs, recurring, err := RecurringOfMember(ctx, q, memberID)
	if err != nil {
		return nil, err
	}
	chargedRows, err := q.ChargedPeriods(ctx, memberID)
	if err != nil {
		return nil, err
	}
	charged := map[membership.Key]bool{}
	for _, c := range chargedRows {
		// Never NULL: the query asks only for charges of a subscription.
		charged[membership.Key{RecurringID: c.SubscriptionID.Int64, Period: *c.Period}] = true
	}

	byID := map[int64]SubscriptionDetail{}
	for _, s := range subs {
		byID[s.ID] = s
	}
	planned := membership.PlanCharges(intervals, recurring, upTo, charged)
	if dryRun || len(planned) == 0 {
		out := make([]AccruedCharge, len(planned))
		for i, c := range planned {
			out[i] = AccruedCharge{SubscriptionID: c.RecurringID, Name: byID[c.RecurringID].Name, Period: c.Period, Amount: -c.Amount}
		}
		return out, nil
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return nil, err
	}

	var posted []AccruedCharge
	for _, c := range planned {
		s, amount := byID[c.RecurringID], -c.Amount
		description := s.Name + " " + string(c.Period)
		debit := ledger.Debit(accounts[ledger.Receivables], amount).For(memberID)
		if s.Invoiced == 1 {
			// The invoice's own entry would post the charge too, so it is
			// made without items and the charge below is put on it.
			inv, err := q.CreateInvoice(ctx, CreateInvoiceParams{
				MemberID: memberID, IssuedOn: c.Period, DueOn: date.DaysAfter(c.Period, DefaultDueDays),
			})
			if err != nil {
				return nil, err
			}
			if err := q.SetInvoiceReference(ctx, SetInvoiceReferenceParams{
				Reference: optional(reference.ForInvoice(inv)), ID: inv,
			}); err != nil {
				return nil, err
			}
			debit = debit.On(inv)
		}
		period := c.Period
		_, ok, err := Post(ctx, q, ledger.Entry{
			Date: c.Period, Description: description,
			SubscriptionID: c.RecurringID, Period: &period, CreatedBy: actor,
			Lines: []ledger.Line{debit, ledger.Credit(s.IncomeAccountID, amount)},
		})
		if err != nil {
			return nil, err
		}
		if ok {
			posted = append(posted, AccruedCharge{SubscriptionID: s.ID, Name: s.Name, Period: c.Period, Amount: amount})
		}
	}
	return posted, tx.Commit()
}

// MonthlyFeeByMember is what each member's subscriptions come to per month
// on day d.
func MonthlyFeeByMember(ctx context.Context, q *Queries, d date.Date) (map[int64]money.Cents, error) {
	byMember, err := RecurringByMember(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]money.Cents, len(byMember))
	for id, rs := range byMember {
		out[id] = membership.MonthlyFee(rs, d)
	}
	return out, nil
}

// Intervals reads a member's membership intervals in domain form.
func Intervals(ctx context.Context, q *Queries, memberID int64) ([]membership.Interval, error) {
	rows, err := q.IntervalsOfMember(ctx, memberID)
	if err != nil {
		return nil, err
	}
	out := make([]membership.Interval, len(rows))
	for i, r := range rows {
		out[i] = membership.Interval{StartedOn: r.StartedOn, EndedOn: r.EndedOn, Reason: r.Reason.String}
	}
	return out, nil
}

// StatusByMember derives every member's status in one query.
func StatusByMember(ctx context.Context, q *Queries) (map[int64]membership.Status, error) {
	rows, err := q.AllIntervals(ctx)
	if err != nil {
		return nil, err
	}
	byMember := map[int64][]membership.Interval{}
	for _, r := range rows {
		byMember[r.MemberID] = append(byMember[r.MemberID],
			membership.Interval{StartedOn: r.StartedOn, EndedOn: r.EndedOn, Reason: r.Reason.String})
	}
	out := make(map[int64]membership.Status, len(byMember))
	for id, ivs := range byMember {
		out[id] = membership.StatusOf(ivs)
	}
	return out, nil
}

// DisplayName is how a member is listed: "Last First", or whichever of the
// two they have.
func DisplayName(first, last sql.NullString) string {
	switch {
	case first.String == "":
		return last.String
	case last.String == "":
		return first.String
	}
	return last.String + " " + first.String
}

func optional(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
