package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

// SuspenseItem is a payment nobody has matched yet, with the member whose
// name the payer's matches, if exactly one does. A name match is only ever
// a suggestion: a wrong one credits the wrong person's membership.
type SuspenseItem struct {
	labdb.SuspenseEntriesRow
	Suggested     int64
	SuggestedName string
}

// Suspense lists the payments in suspense, oldest first.
func Suspense(ctx context.Context, q *labdb.Queries) ([]SuspenseItem, error) {
	rows, err := q.SuspenseEntries(ctx)
	if err != nil {
		return nil, err
	}
	members, err := q.ListMembers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SuspenseItem, len(rows))
	for i, r := range rows {
		out[i] = SuspenseItem{SuspenseEntriesRow: r}
		var hits []labdb.ListMembersRow
		for _, m := range members {
			if NameMatches(labdb.DisplayName(m.FirstNames, m.LastName), r.Counterparty.String) {
				hits = append(hits, m)
			}
		}
		if len(hits) == 1 {
			out[i].Suggested = hits[0].ID
			out[i].SuggestedName = labdb.DisplayName(hits[0].FirstNames, hits[0].LastName)
		}
	}
	return out, nil
}

// nameParts are a name's words in lower case without accents, leaving out
// one-letter ones.
func nameParts(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	var out []string
	for _, f := range strings.Fields(b.String()) {
		if len([]rune(f)) > 1 {
			out = append(out, f)
		}
	}
	return out
}

// NameMatches reports whether every part of a member's name is among the
// payer's name parts, in any order: "Aino Virtanen" matches "VIRTANEN AINO
// MARIA".
func NameMatches(member, payer string) bool {
	mp, pp := nameParts(member), nameParts(payer)
	if len(mp) == 0 || len(pp) == 0 {
		return false
	}
	have := map[string]bool{}
	for _, p := range pp {
		have[p] = true
	}
	for _, p := range mp {
		if !have[p] {
			return false
		}
	}
	return true
}

// SuspenseChange is what member_change records when the board matches a
// payment out of suspense.
const SuspenseChange = "suspense-resolved"

// ErrNotInSuspense means the payment is not in suspense, or has been matched.
var ErrNotInSuspense = errors.New("that payment is not in suspense")

// ErrNotTheirInvoice means the invoice named is not the member's.
var ErrNotTheirInvoice = errors.New("that invoice is not the member's")

func inSuspense(ctx context.Context, q *labdb.Queries, entryID int64) (labdb.SuspenseEntriesRow, error) {
	rows, err := q.SuspenseEntries(ctx)
	if err != nil {
		return labdb.SuspenseEntriesRow{}, err
	}
	for _, r := range rows {
		if r.ID == entryID {
			return r, nil
		}
	}
	return labdb.SuspenseEntriesRow{}, ErrNotInSuspense
}

// Resolve credits a payment in suspense to a member, and to one of their
// invoices if invoiceID is not zero, and records it in the member's change
// log.
func Resolve(ctx context.Context, db *sql.DB, entryID, memberID, invoiceID int64, on date.Date, by string) (int64, error) {
	detail := &suspenseDetail{Payment: entryID, Invoice: invoiceID}
	var id int64
	_, err := labdb.ChangeMember(ctx, db, memberID, labdb.Change{Actor: by, Action: SuspenseChange, Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			row, err := inSuspense(ctx, q, entryID)
			if err != nil {
				return false, err
			}
			if invoiceID != 0 {
				invs, err := q.InvoicesOfMember(ctx, memberID)
				if err != nil {
					return false, err
				}
				found := false
				for _, inv := range invs {
					found = found || inv.ID == invoiceID
				}
				if !found {
					return false, fmt.Errorf("member %d, invoice %d: %w", memberID, invoiceID, ErrNotTheirInvoice)
				}
			}
			if id, err = labdb.MatchSuspense(ctx, q, entryID, memberID, invoiceID, on, by); err != nil {
				return false, err
			}
			detail.Entry, detail.AmountCents, detail.PaidOn = id, row.CreditCents, row.EntryDate
			return true, nil
		})
	if errors.Is(err, labdb.ErrNoMember) {
		return 0, fmt.Errorf("no member %d", memberID)
	}
	return id, err
}

// suspenseDetail is what the member's history records of a payment matched
// to them out of suspense.
type suspenseDetail struct {
	Payment     int64       `json:"paymentEntry"`
	Entry       int64       `json:"entry"`
	Invoice     int64       `json:"invoice,omitempty"`
	AmountCents money.Cents `json:"amountCents"`
	PaidOn      date.Date   `json:"paidOn"`
}

// Dismiss takes a payment out of suspense as not any member's: a donation,
// a sale, a refund from a supplier. It goes to other income. Like Resolve,
// it can be done once per payment.
func Dismiss(ctx context.Context, db *sql.DB, entryID int64, on date.Date, by, language string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	row, err := inSuspense(ctx, q, entryID)
	if err != nil {
		return 0, err
	}
	accounts, err := labdb.LoadAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	other, err := EnsureAccount(ctx, q, ledger.OtherIncome, language)
	if err != nil {
		return 0, err
	}
	id, posted, err := labdb.Post(ctx, q, ledger.Entry{
		Date: on, Description: fmt.Sprintf("Unallocated receipt %d is not a member's payment", entryID),
		Source: labdb.SuspenseSource, SourceID: strconv.FormatInt(entryID, 10), CreatedBy: by,
		Lines: []ledger.Line{ledger.Debit(accounts[ledger.Suspense], row.CreditCents), ledger.Credit(other, row.CreditCents)},
	})
	if err != nil {
		return 0, err
	}
	if !posted {
		return 0, ErrNotInSuspense
	}
	return id, tx.Commit()
}
