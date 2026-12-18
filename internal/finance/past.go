package finance

// Past entries are a member's account from before Kilta took it over, as
// another system kept it: payments and charges, each on its day, described
// as that system described them. What a charge was for (which plan, which
// period) is often not known, and nothing here needs it. They are posted
// against the opening balances account, as opening balances are, so they
// touch neither the bank nor income: the lab's books for those years are
// done already. A member's opening balance is then only what their past
// entries leave unexplained (PostOpeningBalance).
//
// A past payment that the bank's data also has is the same money, and Kilta
// links the stored bank row to it, whichever arrived first: posting a past
// payment looks among the stored rows, and importing a statement looks among
// the past payments. A row and a past payment are linked when the row
// carries the member's reference and has the same amount, booked (or, failing
// that, with a value date) on the past payment's day. Pairs alike in all of
// that are interchangeable, so they are linked in order. Nobody can go
// through ten years of payments by hand; what is left over on either side is
// what UnmatchedPast lists for a person.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// PastEntry is one line of a member's account from before Kilta took it over.
type PastEntry struct {
	MemberID int64
	On       date.Date
	// From the member's side: positive is a payment, negative a charge.
	Amount      money.Cents
	Description string // "Payment" or "Charge", in the lab's words, if empty
	// Where it came from and that system's id for it: with an id, the same
	// past entry is only ever recorded once, so a migration can run again.
	Source, SourceID string
	By               string
	Language         string // for the account it creates, if it has to
}

// PastResult is what posting a past entry did.
type PastResult struct {
	EntryID int64
	// False when it had been recorded before; nothing was posted.
	Posted bool
	// The stored bank row it was linked to, if any.
	BankTransactionID int64
}

// PostPastEntry posts a past entry and links it to a stored bank row if it is
// a payment the bank has. It refuses, with labdb.ErrConflict, a day on or
// after the one bank payments credit members from, and a member who has an
// opening balance already: that counts everything before it, so past entries
// come first.
func PostPastEntry(ctx context.Context, q *labdb.Queries, p PastEntry) (PastResult, error) {
	if p.Amount == 0 {
		return PastResult{}, &labdb.Invalid{Reason: "a past entry cannot be zero"}
	}
	if p.Source == RegistrySource {
		return PastResult{}, &labdb.Invalid{Reason: "source " + RegistrySource + " is for opening balances"}
	}
	if p.SourceID != "" {
		// Checked before the rules below, so a migration that runs again
		// after the opening balances is told its entries are there, not
		// refused.
		if n, err := q.BankEntryExists(ctx, labdb.BankEntryExistsParams{Source: optional(p.Source), SourceID: optional(p.SourceID)}); err != nil {
			return PastResult{}, err
		} else if n != 0 {
			return PastResult{}, nil
		}
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return PastResult{}, err
	}
	if s.CreditFrom != nil && p.On >= *s.CreditFrom {
		return PastResult{}, fmt.Errorf("%w: bank payments credit members from %s, so a past entry must be dated before it", labdb.ErrConflict, *s.CreditFrom)
	}
	if n, err := q.BankEntryExists(ctx, labdb.BankEntryExistsParams{Source: optional(RegistrySource), SourceID: optional(openingSourceID(p.MemberID))}); err != nil {
		return PastResult{}, err
	} else if n != 0 {
		return PastResult{}, fmt.Errorf("%w: the member has an opening balance, which counts everything before it: post past entries before it", labdb.ErrConflict)
	}
	account, err := EnsureAccount(ctx, q, ledger.OpeningBalances, p.Language)
	if err != nil {
		return PastResult{}, err
	}
	description := p.Description
	if description == "" {
		description = pastDescription(p.Amount, p.Language)
	}
	id, posted, err := labdb.PostAdjustment(ctx, q, p.MemberID, labdb.Adjustment{
		Date: p.On, Amount: p.Amount, AccountID: account, Description: description,
		Source: p.Source, SourceID: p.SourceID, CreatedBy: p.By,
	})
	if err != nil || !posted {
		return PastResult{}, err
	}
	res := PastResult{EntryID: id, Posted: true}
	if p.Amount < 0 {
		return res, nil
	}
	if _, err := linkPastPayments(ctx, q, p.MemberID, string(p.On)); err != nil {
		return res, err
	}
	row, err := q.BankTransactionOfEntry(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	res.BankTransactionID = row
	return res, nil
}

func pastDescription(amount money.Cents, language string) string {
	switch {
	case amount > 0 && language == "fi":
		return "Maksu"
	case amount > 0:
		return "Payment"
	case language == "fi":
		return "Veloitus"
	}
	return "Charge"
}

// LinkPastPayments links stored bank rows that were never posted to the past
// payments they are, for one member, or for everyone with memberID 0. It
// returns how many it linked.
func LinkPastPayments(ctx context.Context, q *labdb.Queries, memberID int64) (int, error) {
	return linkPastPayments(ctx, q, memberID, "")
}

// linkPastPayments is LinkPastPayments, for past payments on one day if on
// is not empty: a migration posts thousands, one at a time.
func linkPastPayments(ctx context.Context, q *labdb.Queries, memberID int64, on string) (int, error) {
	pairs, err := q.BankPastPaymentCandidates(ctx, labdb.BankPastPaymentCandidatesParams{MemberID: memberID, On: on})
	if err != nil {
		return 0, err
	}
	rows, entries := map[int64]bool{}, map[int64]bool{}
	n := 0
	for _, p := range pairs {
		if rows[p.TransactionID] || entries[p.EntryID] {
			continue
		}
		rows[p.TransactionID], entries[p.EntryID] = true, true
		if err := q.BankSetEntry(ctx, labdb.BankSetEntryParams{EntryID: sql.NullInt64{Int64: p.EntryID, Valid: true}, ID: p.TransactionID}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// UnmatchedPayment is one side of a pair that matching could not make.
type UnmatchedPayment struct {
	MemberID    int64       `json:"memberId"`
	Date        date.Date   `json:"date" format:"date"`
	AmountCents money.Cents `json:"amountCents"`
	// The past payment, for one the bank has no row for; the bank row, for
	// one no past payment was found for.
	EntryID           int64  `json:"entryId,omitempty"`
	BankTransactionID int64  `json:"bankTransactionId,omitempty"`
	Description       string `json:"description,omitempty"`
	Counterparty      string `json:"counterparty,omitempty"`
	Reference         string `json:"reference,omitempty"`
}

// Unmatched is what matching past payments to bank rows left over, oldest
// first: each is worth a look, but none is necessarily wrong.
type Unmatched struct {
	// Past payments on days the stored bank data covers that no row was
	// linked to: paid in cash, or recorded on another day or for another
	// amount than the bank has.
	PastPayments []UnmatchedPayment `json:"pastPayments"`
	// Rows with a member's reference, on days the past entries cover, that
	// no past payment was linked to: money the other system did not record,
	// or recorded differently.
	BankPayments []UnmatchedPayment `json:"bankPayments"`
}

// UnmatchedPast lists what matching past payments to bank rows left over.
func UnmatchedPast(ctx context.Context, q *labdb.Queries) (Unmatched, error) {
	out := Unmatched{PastPayments: []UnmatchedPayment{}, BankPayments: []UnmatchedPayment{}}
	past, err := q.BankUnmatchedPastPayments(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range past {
		out.PastPayments = append(out.PastPayments, UnmatchedPayment{
			MemberID: p.MemberID, Date: p.EntryDate, AmountCents: p.AmountCents, EntryID: p.EntryID, Description: p.Description,
		})
	}
	rows, err := q.BankUnmatchedMemberPayments(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.BankPayments = append(out.BankPayments, UnmatchedPayment{
			MemberID: r.MemberID, Date: r.BookedOn, AmountCents: r.AmountCents, BankTransactionID: r.ID,
			Counterparty: r.Counterparty.String, Reference: r.Reference.String,
		})
	}
	return out, nil
}
