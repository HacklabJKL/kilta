package finance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Balances are never summed from zero. Someone records a known balance at
// the end of a day (31.12., from the bank), and any other day's balance is
// that figure plus or minus the transactions in between. Two recorded
// balances also check each other: if the transactions between them do not
// account for the difference, a journal is missing or a row was lost.

// Balance is the account's balance at the end of a day, and the recorded
// balance it was derived from.
type Balance struct {
	Amount money.Cents
	From   date.Date
}

// BalanceAt is the balance at the end of a day, from the nearest recorded
// balance before it or, failing that, after it. ok is false when nothing is
// recorded.
func BalanceAt(ctx context.Context, q *labdb.Queries, on date.Date) (Balance, bool, error) {
	before, err := q.FinanceBalanceOnOrBefore(ctx, on)
	if err == nil {
		m, err := q.FinanceMovement(ctx, labdb.FinanceMovementParams{AfterDate: before.AsOf, ToDate: on})
		return Balance{Amount: before.AmountCents + m, From: before.AsOf}, err == nil, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Balance{}, false, err
	}
	after, err := q.FinanceBalanceAfter(ctx, on)
	if errors.Is(err, sql.ErrNoRows) {
		return Balance{}, false, nil
	}
	if err != nil {
		return Balance{}, false, err
	}
	m, err := q.FinanceMovement(ctx, labdb.FinanceMovementParams{AfterDate: on, ToDate: after.AsOf})
	return Balance{Amount: after.AmountCents - m, From: after.AsOf}, err == nil, err
}

// RecordedBalance is a balance someone recorded, checked against the one
// before it.
type RecordedBalance struct {
	AsOf       date.Date
	Amount     money.Cents
	RecordedBy string
	// What the previous recorded balance and the transactions since make
	// it; nil for the first.
	Expected *money.Cents
}

// Difference is the recorded balance less the expected one: zero when they
// agree.
func (r RecordedBalance) Difference() money.Cents {
	if r.Expected == nil {
		return 0
	}
	return r.Amount - *r.Expected
}

// RecordedBalances lists the recorded balances, oldest first.
func RecordedBalances(ctx context.Context, q *labdb.Queries) ([]RecordedBalance, error) {
	rows, err := q.FinanceBalances(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RecordedBalance, len(rows))
	for i, r := range rows {
		out[i] = RecordedBalance{AsOf: r.AsOf, Amount: r.AmountCents, RecordedBy: r.RecordedBy.String}
		if i > 0 {
			prev := rows[i-1]
			m, err := q.FinanceMovement(ctx, labdb.FinanceMovementParams{AfterDate: prev.AsOf, ToDate: r.AsOf})
			if err != nil {
				return nil, err
			}
			expected := prev.AmountCents + m
			out[i].Expected = &expected
		}
	}
	return out, nil
}

// RecordBalance records the bank's balance at the end of a day, replacing
// one recorded for that day.
func RecordBalance(ctx context.Context, q *labdb.Queries, on date.Date, amount money.Cents, by string) error {
	return q.FinanceRecordBalance(ctx, labdb.FinanceRecordBalanceParams{AsOf: on, AmountCents: amount, RecordedBy: optional(by)})
}

// CategoryTotal is the money in or out of one category in a year.
type CategoryTotal struct {
	CategoryID int64 // 0: none
	Name       string
	Amount     money.Cents
	Count      int64
}

// YearReport is a calendar year of the account.
type YearReport struct {
	Year              int
	Start, End        *Balance // at the end of the year before, and of this one
	Income, Spending  []CategoryTotal
	InTotal, OutTotal money.Cents
	FirstOn, LastOn   *date.Date // the first and last transactions imported for the year
	Current           *Balance   // at the last day anything is known for, if before the year ends
	CurrentOn         date.Date
}

// Years lists the years there are transactions for, newest first.
func Years(ctx context.Context, q *labdb.Queries) ([]int, error) {
	ys, err := q.FinanceYears(ctx)
	out := make([]int, len(ys))
	for i, y := range ys {
		out[i] = int(y)
	}
	return out, err
}

func yearBounds(year int) (date.Date, date.Date) {
	y := strconv.Itoa(year)
	return date.Date(y + "-01-01"), date.Date(y + "-12-31")
}

// Report is a year's income and spending by category, and the balances.
func Report(ctx context.Context, q *labdb.Queries, year int) (YearReport, error) {
	if year < 1900 || year > 9999 {
		return YearReport{}, fmt.Errorf("year %d", year)
	}
	from, to := yearBounds(year)
	r := YearReport{Year: year}
	totals, err := q.FinanceCategoryTotals(ctx, labdb.FinanceCategoryTotalsParams{FromDate: from, ToDate: to})
	if err != nil {
		return r, err
	}
	for _, t := range totals {
		c := CategoryTotal{CategoryID: t.CategoryID.Int64, Name: t.Name, Amount: t.TotalCents, Count: t.Count}
		if t.Income == 1 {
			r.Income = append(r.Income, c)
			r.InTotal += c.Amount
		} else {
			r.Spending = append(r.Spending, c)
			r.OutTotal += c.Amount
		}
	}
	span, err := q.FinanceSpan(ctx, labdb.FinanceSpanParams{FromDate: from, ToDate: to})
	if err != nil {
		return r, err
	}
	r.FirstOn, r.LastOn = span.FirstOn, span.LastOn
	if b, ok, err := BalanceAt(ctx, q, date.DaysAfter(from, -1)); err != nil {
		return r, err
	} else if ok {
		r.Start = &b
	}
	if b, ok, err := BalanceAt(ctx, q, to); err != nil {
		return r, err
	} else if ok {
		r.End = &b
	}
	// Until journals reach the end of the year, the balance on the last day
	// known, rather than one labelled 31.12. that cannot be known yet.
	last, err := q.FinanceLastBooked(ctx)
	if err != nil {
		return r, err
	}
	latest := date.Date("")
	if last != nil {
		latest = *last
	}
	if bs, err := q.FinanceBalances(ctx); err != nil {
		return r, err
	} else if n := len(bs); n > 0 && bs[n-1].AsOf > latest {
		latest = bs[n-1].AsOf
	}
	if latest != "" && latest < to && latest >= from {
		if b, ok, err := BalanceAt(ctx, q, latest); err != nil {
			return r, err
		} else if ok {
			r.Current, r.CurrentOn = &b, latest
		}
	}
	return r, nil
}

// Transaction is one row of the transactions list.
type Transaction struct {
	labdb.FinanceTransactionsRow
	Category string
}

// Filter picks transactions: a year (0 for all) and a category (0 for any,
// -1 for none).
type Filter struct {
	Year     int
	Category int64
}

// Transactions lists the transactions a filter picks, newest first.
func Transactions(ctx context.Context, q *labdb.Queries, f Filter) ([]Transaction, error) {
	from, to := date.Date("0001-01-01"), date.Date("9999-12-31")
	if f.Year != 0 {
		from, to = yearBounds(f.Year)
	}
	params := labdb.FinanceTransactionsParams{FromDate: from, ToDate: to}
	switch {
	case f.Category > 0:
		params.CategoryID = f.Category
	case f.Category < 0:
		params.Uncategorised = 1
	}
	rows, err := q.FinanceTransactions(ctx, params)
	if err != nil {
		return nil, err
	}
	cats, err := q.FinanceCategories(ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, c := range cats {
		names[c.ID] = c.Name
	}
	out := make([]Transaction, len(rows))
	for i, r := range rows {
		out[i] = Transaction{FinanceTransactionsRow: r, Category: names[r.CategoryID.Int64]}
	}
	return out, nil
}
