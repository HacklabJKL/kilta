package labdb

// Changes the board makes to a member: details, status, fees and ledger
// entries. Each runs in one transaction with the record of who made it
// (member_change) and, except for ledger entries, a raise of the member's
// version, so a client can refuse to overwrite a change it has not seen.
//
// The rules follow membership's API (POST /api/members/:id/status, /fees,
// /entries); where Kilta's books differ, Kilta's model wins: a fee is a
// recurring charge, and a correction is a balanced journal entry.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Invalid is a change that cannot be made as asked. Its message says why, in
// words meant for the person who asked.
type Invalid struct{ Reason string }

func (e *Invalid) Error() string { return e.Reason }

func invalid(format string, a ...any) error { return &Invalid{Reason: fmt.Sprintf(format, a...)} }

// Change says who is changing a member, and optionally on which version.
// Door access (access.go) uses only Actor and IfVersion.
type Change struct {
	Actor string
	// The version the caller read; zero to change whatever the version is.
	IfVersion int64
	Action    string
	// What was asked for, in the request's own terms. Stored as JSON.
	Detail any
	// Ledger entries only append, so they neither check nor raise the
	// version. They are still recorded in the history.
	Append bool
}

// ChangeMember runs fn in a transaction. If fn reports a change, the
// member's version goes up (unless c.Append) and c is recorded in their
// history. With c.IfVersion set, nothing happens unless the member is still
// at that version.
func ChangeMember(ctx context.Context, db *sql.DB, memberID int64, c Change, fn func(q *Queries) (changed bool, err error)) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	q := New(tx)

	version, err := q.MemberVersion(ctx, memberID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNoMember
	}
	if err != nil {
		return false, err
	}
	if c.IfVersion != 0 && !c.Append && c.IfVersion != version {
		return false, &VersionConflictError{Version: version}
	}
	changed, err := fn(q)
	if err != nil || !changed {
		return false, err
	}
	if !c.Append {
		if _, err := q.BumpMemberVersion(ctx, memberID); err != nil {
			return false, err
		}
	}
	if err := recordChange(ctx, q, memberID, c); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func recordChange(ctx context.Context, q *Queries, memberID int64, c Change) error {
	var detail sql.NullString
	if c.Detail != nil {
		b, err := json.Marshal(c.Detail)
		if err != nil {
			return err
		}
		detail = sql.NullString{String: string(b), Valid: true}
	}
	return q.RecordMemberChange(ctx, RecordMemberChangeParams{
		Actor: c.Actor, MemberID: memberID, Action: c.Action, Detail: detail,
	})
}

// CreateMember adds a member (see AddMember) and records who did.
func CreateMember(ctx context.Context, db *sql.DB, m NewMember, c Change) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := New(tx)
	id, err := addMember(ctx, q, m)
	if errors.Is(err, ErrNoName) {
		return 0, &Invalid{Reason: err.Error()}
	}
	if err != nil {
		return 0, err
	}
	if err := recordChange(ctx, q, id, c); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// ------------------------------------------------------------------ details

// DetailsPatch is a change to a member's details. A nil field is left as it
// is; a pointer to "" (or to zero, or an empty date) clears it.
type DetailsPatch struct {
	FirstNames, LastName, Nick, Email, Phone, Language, Municipality, Notes *string
	BirthYear                                                               *int64
	JoinedOn                                                                *date.Date
}

// UpdateDetails applies a patch and returns the names of the fields that
// actually changed, in the API's spelling.
func UpdateDetails(ctx context.Context, q *Queries, memberID int64, p DetailsPatch) ([]string, error) {
	m, err := q.GetMember(ctx, memberID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoMember
	}
	if err != nil {
		return nil, err
	}
	next := UpdateMemberDetailsParams{
		FirstNames: m.FirstNames, LastName: m.LastName, Nick: m.Nick, Email: m.Email, Phone: m.Phone,
		Language: m.Language, Municipality: m.Municipality, BirthYear: m.BirthYear, JoinedOn: m.JoinedOn,
		Notes: m.Notes, ID: memberID,
	}
	var changed []string
	text := func(name string, to *string, field *sql.NullString) {
		if to == nil {
			return
		}
		v := optional(strings.TrimSpace(*to))
		if v != *field {
			*field = v
			changed = append(changed, name)
		}
	}
	text("firstNames", p.FirstNames, &next.FirstNames)
	text("lastName", p.LastName, &next.LastName)
	text("nick", p.Nick, &next.Nick)
	text("email", p.Email, &next.Email)
	text("phone", p.Phone, &next.Phone)
	text("language", p.Language, &next.Language)
	text("municipality", p.Municipality, &next.Municipality)
	text("notes", p.Notes, &next.Notes)
	if p.BirthYear != nil {
		if y := *p.BirthYear; y != 0 && (y < 1900 || y > 2100) {
			return nil, invalid("birth year %d is not a year", y)
		}
		if v := optionalID(*p.BirthYear); v != next.BirthYear {
			next.BirthYear = v
			changed = append(changed, "birthYear")
		}
	}
	if p.JoinedOn != nil {
		var to *date.Date
		if *p.JoinedOn != "" {
			d := *p.JoinedOn
			to = &d
		}
		if (to == nil) != (next.JoinedOn == nil) || (to != nil && *to != *next.JoinedOn) {
			next.JoinedOn = to
			changed = append(changed, "joinedOn")
		}
	}
	if !next.FirstNames.Valid && !next.LastName.Valid {
		return nil, &Invalid{Reason: ErrNoName.Error()}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return changed, q.UpdateMemberDetails(ctx, next)
}

// ------------------------------------------------------------------- status

// SetStatus moves a member to a status on day on (see membership.PlanStatus
// for the rules). explicitDate says on was asked for rather than defaulted
// to today. An applicant who joins gets on as their join date.
func SetStatus(ctx context.Context, q *Queries, memberID int64, to membership.Status, on date.Date, explicitDate bool) (membership.StatusPlan, error) {
	m, err := q.GetMember(ctx, memberID)
	if errors.Is(err, sql.ErrNoRows) {
		return membership.StatusPlan{}, ErrNoMember
	}
	if err != nil {
		return membership.StatusPlan{}, err
	}
	intervals, err := Intervals(ctx, q, memberID)
	if err != nil {
		return membership.StatusPlan{}, err
	}
	plan, err := membership.PlanStatus(intervals, to, on, explicitDate)
	if err != nil {
		return plan, &Invalid{Reason: err.Error()}
	}
	switch {
	case plan.Start:
		if err := q.AddInterval(ctx, AddIntervalParams{
			MemberID: memberID, StartedOn: plan.On, Reason: optional(plan.StartReason),
		}); err != nil {
			return plan, err
		}
		if m.JoinedOn == nil {
			if err := q.SetJoinedOn(ctx, SetJoinedOnParams{JoinedOn: &plan.On, ID: memberID}); err != nil {
				return plan, err
			}
		}
	case plan.UpdateLatest:
		latest, err := q.LatestInterval(ctx, memberID)
		if err != nil {
			return plan, err
		}
		endOn := latest.EndedOn
		if plan.EndOn != nil {
			endOn = plan.EndOn
		}
		if err := q.UpdateInterval(ctx, UpdateIntervalParams{
			EndedOn: endOn, Reason: optional(plan.EndReason), ID: latest.ID,
		}); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// --------------------------------------------------------------------- fees

// FeeChange sets what a member pays from a day on. In Kilta a fee is a
// recurring charge, and posted charges never change, so a new amount ends the
// charge it replaces and starts a new one on the next day the old one would
// have fallen on that has not been charged yet.
type FeeChange struct {
	// Which of the member's recurring charges. Zero to pick the one that
	// runs on From (by Name, if given); a member with none gets a new one.
	RecurringChargeID int64
	// Picks the charge by name, and names a new one.
	Name string
	// Names a new charge when Name is empty: the lab's word for its fee.
	DefaultName string
	Amount      money.Cents
	// How often; zero keeps the old schedule, or monthly for a new charge.
	EveryMonths int
	From        date.Date
	// For a new charge only: the day its schedule starts on. Zero for the
	// first 1st of a month on or after From.
	StartsOn date.Date
	Note     string
}

// FeeResult says what SetFee did.
type FeeResult struct {
	Changed bool
	// The charge now in force from StartsOn: new, or changed in place.
	RecurringChargeID int64
	// The charge that was ended, if any, on the day before StartsOn.
	EndedID  int64
	StartsOn date.Date
}

// SetFee changes a member's fee from a day on. Charges already posted keep
// their amount.
func SetFee(ctx context.Context, q *Queries, memberID int64, f FeeChange) (FeeResult, error) {
	if f.Amount < 0 {
		return FeeResult{}, invalid("a fee cannot be negative")
	}
	if f.EveryMonths < 0 || f.EveryMonths > 120 {
		return FeeResult{}, invalid("everyMonths must be between 1 and 120")
	}
	charges, err := q.RecurringChargesOfMember(ctx, memberID)
	if err != nil {
		return FeeResult{}, err
	}
	target, err := pickCharge(charges, f)
	if err != nil {
		return FeeResult{}, err
	}

	if target == nil {
		if f.Amount == 0 {
			return FeeResult{}, nil
		}
		if f.Name == "" {
			f.Name = f.DefaultName
		}
		if f.Name == "" {
			return FeeResult{}, invalid("a new recurring charge needs a name")
		}
		starts := f.StartsOn
		if starts == "" {
			starts = membership.FirstOfMonthOnOrAfter(f.From)
		}
		accounts, err := LoadAccounts(ctx, q)
		if err != nil {
			return FeeResult{}, err
		}
		id, err := AddRecurringCharge(ctx, q, accounts, memberID, NewRecurringCharge{
			Name: f.Name, Amount: f.Amount, EveryMonths: f.EveryMonths, StartsOn: starts, Note: f.Note,
		})
		if err != nil {
			return FeeResult{}, err
		}
		return FeeResult{Changed: true, RecurringChargeID: id, StartsOn: starts}, nil
	}

	every := int64(f.EveryMonths)
	if every == 0 {
		every = target.EveryMonths
	}
	if f.Amount == target.AmountCents && every == target.EveryMonths {
		return FeeResult{RecurringChargeID: target.ID, StartsOn: target.StartsOn}, nil
	}
	// The first day the old charge would fall on that is from From on and
	// has not been charged.
	from := f.From
	last, err := q.LastChargedPeriod(ctx, target.ID)
	if err != nil {
		return FeeResult{}, err
	}
	if last != nil && *last >= from {
		from = date.DaysAfter(*last, 1)
	}
	r := Recurring([]RecurringCharge{*target})[0]
	next, ok := r.NextOnOrAfter(from)
	if !ok {
		return FeeResult{}, invalid("%s ends on %s, before %s", target.Name, *target.EndsOn, from)
	}

	if next == target.StartsOn {
		// Nothing has been charged yet: change it where it is.
		note := target.Note
		if f.Note != "" {
			note = optional(f.Note)
		}
		if err := q.ChangeRecurringCharge(ctx, ChangeRecurringChargeParams{
			AmountCents: f.Amount, EveryMonths: every, Note: note, ID: target.ID,
		}); err != nil {
			return FeeResult{}, err
		}
		return FeeResult{Changed: true, RecurringChargeID: target.ID, StartsOn: next}, nil
	}

	if err := q.EndRecurringCharge(ctx, EndRecurringChargeParams{
		EndsOn: ptr(date.DaysAfter(next, -1)), ID: target.ID,
	}); err != nil {
		return FeeResult{}, err
	}
	res := FeeResult{Changed: true, EndedID: target.ID, StartsOn: next}
	if f.Amount == 0 {
		return res, nil
	}
	id, err := q.AddRecurringCharge(ctx, AddRecurringChargeParams{
		MemberID: memberID, Name: target.Name, AmountCents: f.Amount, EveryMonths: every,
		StartsOn: next, EndsOn: target.EndsOn, IncomeAccountID: target.IncomeAccountID,
		Invoiced: target.Invoiced, Note: optional(f.Note),
	})
	if err != nil {
		return FeeResult{}, err
	}
	res.RecurringChargeID = id
	return res, nil
}

// pickCharge finds the recurring charge a fee change is about, or nil when the
// member has none running and a new one should be made.
func pickCharge(charges []RecurringCharge, f FeeChange) (*RecurringCharge, error) {
	if f.RecurringChargeID != 0 {
		for i := range charges {
			if charges[i].ID == f.RecurringChargeID {
				return &charges[i], nil
			}
		}
		return nil, invalid("the member has no recurring charge %d", f.RecurringChargeID)
	}
	var running []*RecurringCharge
	for i, c := range charges {
		if (c.EndsOn == nil || *c.EndsOn >= f.From) && (f.Name == "" || c.Name == f.Name) {
			running = append(running, &charges[i])
		}
	}
	switch len(running) {
	case 0:
		return nil, nil
	case 1:
		return running[0], nil
	}
	return nil, invalid("the member has %d recurring charges running; say which with its id", len(running))
}

// ------------------------------------------------------------------ entries

// Adjustment corrects a member's account by hand. From the member's side, as
// their balance reads: a positive amount is in their favour (a credit, say a
// discount or a write-off), a negative one adds to what they owe.
//
// With an Intent, the amount is given as a positive number and the intent
// says which way it goes and, unless AccountID is set, the account on the
// other side.
type Adjustment struct {
	Date   date.Date
	Amount money.Cents
	Intent Intent
	// The other side of the entry; by the intent, or membership income, if
	// zero.
	AccountID   int64
	Description string
	// What it is about, if anything: the charge a discount is on, the
	// payment a refund gives back. Must be on the member's account.
	RelatesTo int64
	// The invoice it is on, if any: a write-off of what is open on it.
	InvoiceID int64
	// Optional, as for a payment: with an id, the same adjustment is only
	// ever recorded once.
	Source, SourceID string
	CreatedBy        string
}

// PostAdjustment posts an adjustment to a member's account. posted is false
// when one with the same source id was posted before.
func PostAdjustment(ctx context.Context, q *Queries, memberID int64, a Adjustment) (id int64, posted bool, err error) {
	if a.Amount == 0 {
		return 0, false, invalid("an adjustment cannot be zero")
	}
	if strings.TrimSpace(a.Description) == "" {
		return 0, false, invalid("an adjustment needs a description")
	}
	accounts, err := LoadAccounts(ctx, q)
	if err != nil {
		return 0, false, err
	}
	other := a.AccountID
	if a.Intent != "" {
		role, favour, ok := a.Intent.posting()
		if !ok {
			return 0, false, invalid("there is no adjustment %q", a.Intent)
		}
		if a.Amount < 0 {
			return 0, false, invalid("give the amount of a %s without a sign", a.Intent)
		}
		if !favour {
			a.Amount = -a.Amount
		}
		if other == 0 {
			other = accounts[role]
		}
	}
	if other == 0 {
		other = accounts[ledger.MembershipIncome]
	}
	if a.RelatesTo != 0 {
		touches, err := q.EntryTouchesMember(ctx, EntryTouchesMemberParams{EntryID: a.RelatesTo, MemberID: memberID})
		if err != nil {
			return 0, false, err
		}
		if touches == 0 {
			return 0, false, invalid("entry %d is not on this member's account", a.RelatesTo)
		}
	}
	if a.InvoiceID != 0 {
		inv, err := q.GetInvoice(ctx, a.InvoiceID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && inv.MemberID != memberID) {
			return 0, false, invalid("the member has no invoice %d", a.InvoiceID)
		} else if err != nil {
			return 0, false, err
		}
	}
	if other == accounts[ledger.Receivables] {
		return 0, false, invalid("the other side of an adjustment cannot be member receivables")
	}
	receivable, counter := ledger.Credit(accounts[ledger.Receivables], a.Amount), ledger.Debit(other, a.Amount)
	if a.Amount < 0 {
		receivable, counter = ledger.Debit(accounts[ledger.Receivables], -a.Amount), ledger.Credit(other, -a.Amount)
	}
	return Post(ctx, q, ledger.Entry{
		Date: a.Date, Description: a.Description, Source: a.Source, SourceID: a.SourceID, CreatedBy: a.CreatedBy,
		RelatesTo: a.RelatesTo,
		Lines:     []ledger.Line{receivable.For(memberID).On(a.InvoiceID), counter},
	})
}

// PostPayment records a payment (see RecordPayment) inside a transaction the
// caller already has.
func PostPayment(ctx context.Context, q *Queries, p Payment) (PaymentResult, error) {
	return recordPayment(ctx, q, p)
}

// ReverseMemberEntry reverses one of a member's journal entries, one that has
// a line on their account. An entry is reversed once.
func ReverseMemberEntry(ctx context.Context, q *Queries, memberID, entryID int64, on date.Date, why, by string) (int64, error) {
	touches, err := q.EntryTouchesMember(ctx, EntryTouchesMemberParams{EntryID: entryID, MemberID: memberID})
	if err != nil {
		return 0, err
	}
	if touches == 0 {
		return 0, invalid("entry %d is not on this member's account", entryID)
	}
	if strings.TrimSpace(why) == "" {
		why = fmt.Sprintf("Reversal of entry %d", entryID)
	}
	id, err := reverse(ctx, q, entryID, on, why, by)
	if errors.Is(err, ErrAlreadyReversed) {
		return 0, invalid("entry %d is already reversed", entryID)
	}
	return id, err
}

// ------------------------------------------------------------------ accrual

// AccrualResult is what one accrual run posted, or would post.
type AccrualResult struct {
	UpTo    date.Date
	DryRun  bool
	Posted  int
	Members []MemberAccrual
}

// MemberAccrual is one member's part of an accrual run.
type MemberAccrual struct {
	MemberID int64
	Name     string
	Charges  []AccruedCharge
}

// AccrueAll posts every member's missing recurring charges up to and
// including upTo, or with dryRun only says which they are. Safe to run any
// number of times: a period already charged is never charged again. Each
// member is posted in a transaction of their own.
func AccrueAll(ctx context.Context, db *sql.DB, upTo date.Date, actor string, dryRun bool) (AccrualResult, error) {
	res := AccrualResult{UpTo: upTo, DryRun: dryRun}
	ids, err := New(db).MemberIDs(ctx)
	if err != nil {
		return res, err
	}
	for _, id := range ids {
		charges, err := accrueMember(ctx, db, id, upTo, actor, dryRun)
		if err != nil {
			return res, fmt.Errorf("member %d: %w", id, err)
		}
		if len(charges) == 0 {
			continue
		}
		m, err := New(db).GetMember(ctx, id)
		if err != nil {
			return res, err
		}
		res.Posted += len(charges)
		res.Members = append(res.Members, MemberAccrual{
			MemberID: id, Name: DisplayName(m.FirstNames, m.LastName), Charges: charges,
		})
	}
	return res, nil
}

func ptr[T any](v T) *T { return &v }
