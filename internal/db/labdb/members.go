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
	// Recurring charges to start with, such as the membership fee.
	Charges []NewRecurringCharge
}

// NewRecurringCharge is a recurring charge to add.
type NewRecurringCharge struct {
	Name        string
	Amount      money.Cents
	EveryMonths int // 1 if zero
	StartsOn    date.Date
	EndsOn      *date.Date
	// The income account it is credited to; membership income if zero.
	IncomeAccountID int64
	// Send each period on an invoice of its own, with its own reference.
	Invoiced bool
	Note     string
}

// ErrNoName means a member was given neither first names nor a last name.
var ErrNoName = errors.New("a member needs a first or a last name")

// AddMember creates a member with their reference, first membership interval
// and recurring charges, all in one transaction.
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
	if len(m.Charges) > 0 {
		accounts, err := LoadAccounts(ctx, q)
		if err != nil {
			return 0, err
		}
		for _, c := range m.Charges {
			if _, err := AddRecurringCharge(ctx, q, accounts, id, c); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

// MaxChargeDay is the latest day of the month a recurring charge can fall on.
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

// AddRecurringCharge starts charging a member for something on a schedule.
//
// It falls on the day of the month StartsOn does, so that day is at most the
// 28th: a later one would fall short in some months, and a fee change there
// would move the schedule to the shorter day for good.
func AddRecurringCharge(ctx context.Context, q *Queries, accounts Accounts, memberID int64, c NewRecurringCharge) (int64, error) {
	if day := c.StartsOn.Time().Day(); day > MaxChargeDay {
		return 0, invalid("a recurring charge falls on day 1 to %d of the month, not the %dth", MaxChargeDay, day)
	}
	income := c.IncomeAccountID
	if income == 0 {
		income = accounts[ledger.MembershipIncome]
	}
	invoiced := int64(0)
	if c.Invoiced {
		invoiced = 1
	}
	return q.AddRecurringCharge(ctx, AddRecurringChargeParams{
		MemberID:        memberID,
		Name:            c.Name,
		AmountCents:     c.Amount,
		EveryMonths:     int64(max(c.EveryMonths, 1)),
		StartsOn:        c.StartsOn,
		EndsOn:          c.EndsOn,
		IncomeAccountID: income,
		Invoiced:        invoiced,
		Note:            optional(c.Note),
	})
}

// Accrue posts every missing recurring charge for one member up to and
// including upTo, and returns how many it posted. Safe to run any number of
// times.
func Accrue(ctx context.Context, db *sql.DB, memberID int64, upTo date.Date, actor string) (int, error) {
	posted, err := accrueMember(ctx, db, memberID, upTo, actor, false)
	return len(posted), err
}

// AccruedCharge is one period of a recurring charge that accrual posted, or
// would post.
type AccruedCharge struct {
	RecurringChargeID int64
	Name              string
	Period            date.Date
	Amount            money.Cents // positive: what the member is charged
}

// accrueMember posts a member's missing recurring charges up to upTo, or
// with dryRun only works out which they are, and returns them.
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
	recurring, err := q.RecurringChargesOfMember(ctx, memberID)
	if err != nil {
		return nil, err
	}
	chargedRows, err := q.ChargedPeriods(ctx, memberID)
	if err != nil {
		return nil, err
	}
	charged := map[membership.Key]bool{}
	for _, c := range chargedRows {
		// Never NULL: the query asks only for charges of a recurring charge.
		charged[membership.Key{RecurringID: c.RecurringChargeID.Int64, Period: *c.Period}] = true
	}

	byID := map[int64]RecurringCharge{}
	for _, r := range recurring {
		byID[r.ID] = r
	}
	planned := membership.PlanCharges(intervals, Recurring(recurring), upTo, charged)
	if dryRun || len(planned) == 0 {
		out := make([]AccruedCharge, len(planned))
		for i, c := range planned {
			out[i] = AccruedCharge{RecurringChargeID: c.RecurringID, Name: byID[c.RecurringID].Name, Period: c.Period, Amount: -c.Amount}
		}
		return out, nil
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return nil, err
	}

	var posted []AccruedCharge
	for _, c := range planned {
		r, amount := byID[c.RecurringID], -c.Amount
		description := r.Name + " " + string(c.Period)
		debit := ledger.Debit(accounts[ledger.Receivables], amount).For(memberID)
		if r.Invoiced == 1 {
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
			RecurringChargeID: c.RecurringID, Period: &period, CreatedBy: actor,
			Lines: []ledger.Line{debit, ledger.Credit(r.IncomeAccountID, amount)},
		})
		if err != nil {
			return nil, err
		}
		if ok {
			posted = append(posted, AccruedCharge{RecurringChargeID: r.ID, Name: r.Name, Period: c.Period, Amount: amount})
		}
	}
	return posted, tx.Commit()
}

// Recurring converts recurring charges to their domain form.
func Recurring(rows []RecurringCharge) []membership.Recurring {
	out := make([]membership.Recurring, len(rows))
	for i, r := range rows {
		out[i] = membership.Recurring{
			ID: r.ID, Amount: r.AmountCents, EveryMonths: int(r.EveryMonths),
			StartsOn: r.StartsOn, EndsOn: r.EndsOn,
		}
	}
	return out
}

// MonthlyFeeByMember is each member's recurring charges per month on day d.
func MonthlyFeeByMember(ctx context.Context, q *Queries, d date.Date) (map[int64]money.Cents, error) {
	rows, err := q.AllRecurringCharges(ctx)
	if err != nil {
		return nil, err
	}
	byMember := map[int64][]RecurringCharge{}
	for _, r := range rows {
		byMember[r.MemberID] = append(byMember[r.MemberID], r)
	}
	out := make(map[int64]money.Cents, len(byMember))
	for id, rs := range byMember {
		out[id] = membership.MonthlyFee(Recurring(rs), d)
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
