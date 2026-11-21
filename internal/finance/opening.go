package finance

import (
	"context"
	"fmt"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// OpeningBalance is a member's balance on the day Kilta takes over their
// account: it already counts every fee and payment up to that day, so it must
// be the first thing on the account, and bank payments credit members only
// after the latest one (AutoCreditFrom).
type OpeningBalance struct {
	MemberID int64
	On       date.Date
	// From the member's side: negative is what they owe, positive is paid in
	// advance. Never zero: a member who owed nothing needs no entry.
	Balance     money.Cents
	Description string // the lab's words for it if empty
	By          string
	Language    string // for the account it creates, if it has to
}

// PostOpeningBalance posts a member's opening balance, once, against the
// opening balances account. It refuses, with labdb.ErrConflict, a member who
// has one already, a member whose account has anything on or before the day
// (it would be counted twice), and a day on or after the one bank payments
// credit members from. It returns the entry.
func PostOpeningBalance(ctx context.Context, q *labdb.Queries, o OpeningBalance) (int64, error) {
	if o.Balance == 0 {
		return 0, &labdb.Invalid{Reason: "an opening balance cannot be zero: a member who owed nothing needs none"}
	}
	sourceID := openingSourceID(o.MemberID)
	if n, err := q.BankEntryExists(ctx, labdb.BankEntryExistsParams{Source: optional(RegistrySource), SourceID: optional(sourceID)}); err != nil {
		return 0, err
	} else if n != 0 {
		return 0, fmt.Errorf("%w: the member already has an opening balance", labdb.ErrConflict)
	}
	s, err := LoadSetting(ctx, q)
	if err != nil {
		return 0, err
	}
	if s.CreditFrom != nil && o.On >= *s.CreditFrom {
		return 0, fmt.Errorf("%w: bank payments credit members from %s, so an opening balance must be dated before it", labdb.ErrConflict, *s.CreditFrom)
	}
	lines, err := q.StatementOfMember(ctx, o.MemberID)
	if err != nil {
		return 0, err
	}
	for _, l := range lines {
		if l.EntryDate <= o.On {
			return 0, fmt.Errorf("%w: the member's account already has an entry dated %s (%d), which the opening balance would count again", labdb.ErrConflict, l.EntryDate, l.EntryID)
		}
	}
	account, err := EnsureAccount(ctx, q, ledger.OpeningBalances, o.Language)
	if err != nil {
		return 0, err
	}
	description := o.Description
	if description == "" {
		description = "Opening balance"
		if o.Language == "fi" {
			description = "Alkusaldo"
		}
	}
	id, _, err := labdb.PostAdjustment(ctx, q, o.MemberID, labdb.Adjustment{
		Date: o.On, Amount: o.Balance, AccountID: account, Description: description,
		Source: RegistrySource, SourceID: sourceID, CreatedBy: o.By,
	})
	return id, err
}

func openingSourceID(memberID int64) string { return "member/" + strconv.FormatInt(memberID, 10) }
