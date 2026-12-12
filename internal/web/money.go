package web

// The money on a member's page: the statement, the summary, and the board's
// tasks on fees, payments and invoices. The tasks speak the board's terms
// (cancel these fees, refund this payment); labdb turns each into a
// reversal or an adjustment against the account its intent names.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

func registerMoney(mux *http.ServeMux) {
	mux.HandleFunc("POST /members/{id}/payment", board(memberForm(views.DoPayment, recordPayment)))
	mux.HandleFunc("POST /members/{id}/charge", board(memberForm(views.DoCharge, postCharge)))
	mux.HandleFunc("POST /members/{id}/adjustment", board(memberForm(views.DoOther, postAdjustment)))
	mux.HandleFunc("POST /members/{id}/charges", board(memberForm("", onCharges)))
	mux.HandleFunc("POST /members/{id}/refund", board(memberForm(views.DoRefund, refundPayment)))
	mux.HandleFunc("POST /members/{id}/move", board(memberForm(views.DoMove, movePayment)))
	mux.HandleFunc("POST /members/{id}/reverse", board(memberForm(views.DoUndo, reverseEntry)))
	mux.HandleFunc("POST /members/{id}/invoice", board(memberForm("", onInvoice)))
	mux.HandleFunc("POST /members/{id}/match", board(memberForm(views.DoMatch, matchPayment)))
}

// isDefault reports whether an entry's description is one Kilta wrote
// itself rather than a reason someone gave; pages name those entries in
// their own words instead.
func isDefault(description string) bool {
	return slices.Contains(labdb.Defaults, description) ||
		strings.HasPrefix(description, "Reversal of entry ") ||
		strings.HasPrefix(description, "Unallocated receipt ")
}

// statementLines turns the member's account into the statement's lines,
// newest first, each saying what it is and what was done to it since.
func statementLines(ctx context.Context, acc labdb.MemberAccount, board bool) []views.LedgerLine {
	lines := make([]views.LedgerLine, 0, len(acc.Lines))
	at := map[int64]int{} // entry → its first line
	// An entry about another one may be on more than one line (a refund of
	// a payment that paid an invoice and left credit): one note for it.
	noted := map[[2]int64]int{} // {entry, the line it is about} → its note
	var balance money.Cents
	for _, e := range acc.Lines {
		amount := e.CreditCents - e.DebitCents
		balance += amount
		l := views.LedgerLine{
			Entry: e.EntryID, Date: e.EntryDate, Invoice: e.InvoiceID.Int64,
			Amount: amount, After: balance, Undone: acc.UndoneBy[e.EntryID] != 0,
			Left: acc.Left[e.EntryID],
		}
		reason := e.Description
		if isDefault(reason) {
			reason = ""
		}
		credit := amount > 0
		switch {
		case e.ReversesID.Valid:
			l.Kind, l.Reason = views.LineUndo, reason
			if i, ok := at[e.ReversesID.Int64]; ok {
				o := lines[i]
				l.Name, l.About = o.Title(ctx), o.About
				if o.Kind == views.LineFee || o.Kind == views.LineCharge || o.Kind == views.LineInvoice {
					l.Kind = views.LineCancel
				}
				lines[i].Notes = append(lines[i].Notes, views.LineNote{Kind: l.Kind, Date: l.Date})
			}
		case e.Period != nil:
			l.Kind, l.Name = views.LineFee, e.ChargeName.String+" · "+periodLabel(ctx, *e.Period, e.EveryMonths.Int64)
		case e.OtherMemberID != 0:
			l.Kind, l.Name, l.Reason = views.LineMovedOut, e.LineDescription.String, reason
			if credit {
				l.Kind = views.LineMovedIn
			}
		case credit && e.CounterRole == ledger.CreditLosses:
			l.Kind, l.Reason = views.LineWriteOff, reason
		case credit && e.CounterRole == ledger.MembershipIncome && e.InvoiceID.Valid:
			l.Kind, l.Reason = views.LineCancelled, reason
		case credit && (e.CounterRole == ledger.MembershipIncome || e.RelatesToID.Valid && e.CounterRole != ledger.Suspense && e.CounterRole != ledger.Bank):
			l.Kind, l.Reason = views.LineDiscount, reason
		case credit:
			l.Kind, l.How = views.LinePayment, reason
		case e.CounterRole == ledger.Bank:
			l.Kind, l.Reason = views.LineRefund, reason
		case e.InvoiceID.Valid:
			l.Kind, l.Name = views.LineInvoice, cmpOr(e.LineDescription.String, e.Description)
		case e.CounterRole == ledger.MembershipIncome || e.CounterRole == "":
			l.Kind, l.Name = views.LineCharge, e.Description
		default:
			l.Kind, l.Name = views.LineOther, e.Description
		}
		if r := e.RelatesToID.Int64; r != 0 && !e.ReversesID.Valid {
			if i, ok := at[r]; ok && l.Kind != views.LinePayment {
				l.About = lines[i].Title(ctx)
				if k := lines[i].Kind; k == views.LinePayment || k == views.LineMovedIn {
					l.About = i18n.T(ctx).Receipt(strconv.FormatInt(r, 10))
				}
				if n, ok := noted[[2]int64{e.EntryID, int64(i)}]; ok {
					lines[i].Notes[n].Amount += max(amount, -amount)
				} else {
					noted[[2]int64{e.EntryID, int64(i)}] = len(lines[i].Notes)
					lines[i].Notes = append(lines[i].Notes, views.LineNote{Kind: l.Kind, Amount: max(amount, -amount), Date: l.Date, Name: l.Name})
				}
			}
		}
		if amount < 0 && !e.ReversesID.Valid && !e.RelatesToID.Valid && e.OtherMemberID == 0 {
			l.Owed = acc.OwedOn(e.EntryID)
		}
		_, seen := at[e.EntryID]
		// The board acts on an entry once, from its first line: a payment
		// that paid an invoice and left credit is on two.
		if board && !seen && !l.Undone && !e.ReversesID.Valid {
			l.Charge = acc.Charge(e.EntryID)
			l.Payment = acc.Payment(e.EntryID) && l.Left > 0
			l.Undoable = !l.Charge && l.Kind != views.LineFee && l.Kind != views.LineInvoice
		}
		if !seen {
			at[e.EntryID] = len(lines)
		}
		lines = append(lines, l)
	}
	// Undoing something that a refund, a move or a discount was set
	// against would count that part twice: those are undone first.
	for i := range lines {
		if len(lines[i].Notes) > 0 {
			lines[i].Undoable = false
		}
	}
	slices.Reverse(lines)
	return lines
}

// summaryOf is the money summary as the views take it.
func summaryOf(s labdb.Summary) views.MoneySummary {
	return views.MoneySummary{
		Balance: s.Balance, UnpaidSince: s.UnpaidSince, PaidThrough: s.PaidThrough,
		NextFee: s.NextFee, NextFeeAmount: s.NextFeeAmount, NextFeeCovered: s.NextFeeCovered,
	}
}

// pick finds the lines a task acts on, from the entries the request names.
// A line that the task cannot act on is left out.
func pick(lines []views.LedgerLine, do string, entries []string) []views.LedgerLine {
	var out []views.LedgerLine
	for _, l := range lines {
		if !slices.Contains(entries, strconv.FormatInt(l.Entry, 10)) {
			continue
		}
		ok := false
		switch do {
		case views.DoCancel, views.DoWriteOff, views.DoDiscount:
			ok = l.Charge
		case views.DoRefund, views.DoMove:
			ok = l.Payment
		case views.DoUndo:
			ok = l.Undoable
		}
		if ok {
			out = append(out, l)
		}
	}
	return out
}

// pickProblem says why a task picked from a line cannot go ahead, if it
// cannot.
func pickProblem(ctx context.Context, do string, picked []views.LedgerLine, asked int) string {
	switch {
	case (do == views.DoCancel || do == views.DoWriteOff || do == views.DoDiscount) && len(picked) == 0:
		return i18n.T(ctx).PickFees
	case (do == views.DoRefund || do == views.DoMove || do == views.DoUndo) && len(picked) != 1:
		if asked == 0 {
			return i18n.T(ctx).PickPayment
		}
		return i18n.T(ctx).NotThisWay
	}
	return ""
}

// ------------------------------------------------------------- the tasks

// moneyProblem explains what a task refused, in the person's language.
func moneyProblem(ctx context.Context, err error) error {
	t := i18n.T(ctx)
	switch {
	case errors.Is(err, labdb.ErrNothingPicked):
		return problem(t.PickFees)
	case errors.Is(err, labdb.ErrNothingOwed):
		return problem(t.NothingOwedOn)
	case errors.Is(err, labdb.ErrNothingLeft):
		return problem(t.NothingLeft)
	case errors.Is(err, labdb.ErrNotACharge), errors.Is(err, labdb.ErrNotAPayment), errors.Is(err, labdb.ErrSameMember):
		return problem(t.NotThisWay)
	case errors.Is(err, labdb.ErrNoSuchMember):
		return problem(t.PickMember)
	case errors.Is(err, labdb.ErrAlreadyMatched), errors.Is(err, finance.ErrNotInSuspense):
		return problem(t.AlreadyMatched)
	case errors.Is(err, finance.ErrNotTheirInvoice):
		return problem(t.NotThisWay)
	}
	return err
}

// entries reads the entries a form names.
func (f *form) entries() []int64 {
	var out []int64
	for _, s := range f.r.PostForm["entry"] {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			out = append(out, n)
		} else {
			f.fail(i18n.T(f.ctx).NotANumber(s))
		}
	}
	return out
}

func postCharge(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	a := labdb.Adjustment{
		Date: f.date("date", l.Today()), Amount: f.money("amount"), Intent: labdb.IntentCharge,
		Description: f.text("description"), CreatedBy: actor,
	}
	if a.Amount <= 0 {
		f.fail(i18n.T(ctx).BadAmount(f.text("amount")))
	}
	detail := map[string]any{"kind": "charge", "amountCents": a.Amount, "date": a.Date, "description": a.Description}
	return change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			entry, posted, err := labdb.PostAdjustment(ctx, q, id, a)
			detail["entryId"] = entry
			return posted, err
		})
}

func onCharges(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	t := labdb.ChargeTask{Date: f.date("date", l.Today()), Why: f.text("description"), By: actor}
	switch f.text("do") {
	case views.DoCancel:
		t.Intent = labdb.IntentCancel
	case views.DoWriteOff:
		t.Intent = labdb.IntentWriteOff
	case views.DoDiscount:
		t.Intent = labdb.IntentDiscount
		n := f.money("amount")
		if n <= 0 {
			f.fail(i18n.T(ctx).BadAmount(f.text("amount")))
		}
		if f.text("unit") == "percent" {
			if n > money.Euros(100) || n%100 != 0 {
				f.fail(i18n.T(ctx).NotANumber(f.text("amount")))
			}
			t.Percent = int64(n / 100)
		} else {
			t.Amount = n
		}
	default:
		return problem(i18n.T(ctx).BadRequest)
	}
	entries := f.entries()
	detail := map[string]any{"kind": string(t.Intent), "entries": entries, "date": t.Date}
	if t.Why != "" {
		detail["description"] = t.Why
	}
	err := change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			posted, total, err := labdb.OnCharges(ctx, q, id, entries, t)
			detail["posted"], detail["amountCents"] = posted, total
			return err == nil, err
		})
	return moneyProblem(ctx, err)
}

func refundPayment(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	entry, amount, on, why := f.int("entry"), f.money("amount"), f.date("date", l.Today()), f.text("description")
	if amount <= 0 {
		f.fail(i18n.T(ctx).BadAmount(f.text("amount")))
	}
	detail := map[string]any{"kind": "refund", "payment": entry, "amountCents": amount, "date": on}
	err := change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			acc, err := labdb.LoadMemberAccount(ctx, q, id)
			if err != nil {
				return false, err
			}
			if left := acc.Left[entry]; amount > left && left > 0 {
				return false, problem(i18n.T(ctx).MoreThanLeft(i18n.Money(ctx, left)))
			}
			rev, err := labdb.RefundPayment(ctx, q, id, entry, amount, on, why, actor)
			detail["entryId"] = rev
			return err == nil, err
		})
	return moneyProblem(ctx, err)
}

func movePayment(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	entry, to, on, why := f.int("entry"), f.int("to"), f.date("date", l.Today()), f.text("description")
	if to == 0 {
		f.fail(i18n.T(ctx).PickMember)
	}
	detail := map[string]any{"kind": "move", "payment": entry, "to": to, "date": on}
	err := change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			moved, err := labdb.MovePayment(ctx, q, id, to, entry, on, why, actor)
			detail["entryId"] = moved
			return err == nil, err
		})
	return moneyProblem(ctx, err)
}

func onInvoice(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	intent := labdb.IntentCancel
	switch f.text("do") {
	case views.DoCancelInvoice:
	case views.DoWriteOffInvoice:
		intent = labdb.IntentWriteOff
	default:
		return problem(i18n.T(ctx).BadRequest)
	}
	invoice, on, why := f.int("invoice"), f.date("date", l.Today()), f.text("description")
	detail := map[string]any{"kind": string(intent), "invoiceId": invoice, "date": on}
	err := change(ctx, f, l, id, labdb.Change{Actor: actor, Action: "entry", Detail: detail, Append: true},
		func(q *labdb.Queries) (bool, error) {
			entry, amount, err := labdb.OnInvoice(ctx, q, id, invoice, intent, on, why, actor)
			detail["entryId"], detail["amountCents"] = entry, amount
			return err == nil, err
		})
	return moneyProblem(ctx, err)
}

// matchPayment credits a payment waiting in suspense to this member, as the
// finance page's Suspense does, so both record it the same way.
func matchPayment(ctx context.Context, f *form, l *lab.Lab, id int64, actor string) error {
	entry := f.int("entry")
	if entry == 0 {
		f.fail(i18n.T(ctx).PickPayment)
	}
	if f.err != nil {
		return f.err
	}
	_, err := finance.Resolve(ctx, l.DB, entry, id, f.int("invoice"), l.Today(), actor)
	return moneyProblem(ctx, err)
}

// unmatched is the payments waiting in suspense, for the match task.
func unmatched(ctx context.Context, q *labdb.Queries) ([]views.UnmatchedLine, error) {
	rows, err := q.SuspenseEntries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]views.UnmatchedLine, len(rows))
	for i, r := range rows {
		out[i] = views.UnmatchedLine{
			Entry: r.ID, Date: r.EntryDate, Amount: r.CreditCents,
			Payer: r.Counterparty.String, Message: r.Message.String, Refer: r.Reference.String,
		}
	}
	return out, nil
}

// pickFor finds what the task the board opened acts on: lines of the
// statement (?entry=), an invoice (?invoice=), or a member to move a payment
// to. A form that was refused names them in its own fields.
func pickFor(r *http.Request, view *views.MemberView) error {
	ctx := r.Context()
	b := view.Board
	r.ParseForm()
	switch do := view.Do; {
	case slices.Contains([]string{views.DoCancel, views.DoWriteOff, views.DoDiscount, views.DoRefund, views.DoUndo, views.DoMove}, do):
		asked := r.Form["entry"]
		b.Picked = pick(view.Ledger, do, asked)
		if p := pickProblem(ctx, do, b.Picked, len(asked)); p != "" && b.Problem == "" {
			b.Problem = p
		}
		if do == views.DoMove {
			rows, err := lab.FromContext(ctx).Q.ListMembers(ctx)
			if err != nil {
				return err
			}
			for _, m := range rows {
				if m.ID != view.ID {
					b.Members = append(b.Members, views.Option{
						Value: m.ID, Label: labdb.DisplayName(m.FirstNames, m.LastName) + " · " + m.Reference.String,
					})
				}
			}
		}
	case do == views.DoSwitch || do == views.DoEndPlan:
		for i, s := range view.Subscriptions {
			if strconv.FormatInt(s.ID, 10) == r.Form.Get("subscription") && !s.Over {
				b.PickedSubscription = &view.Subscriptions[i]
			}
		}
		if s := b.PickedSubscription; s != nil {
			// Ending it by default ends it on the last day already charged
			// for, as the API does.
			b.EndDefault = b.Today
			every := max(int(s.EveryMonths), 1)
			for k := 0; k < 10_000; k++ {
				if next := date.MonthsAfter(s.StartsOn, k*every); next > b.Today {
					b.EndDefault = max(date.DaysAfter(next, -1), s.StartsOn)
					break
				}
			}
			if s.EndsOn != nil && *s.EndsOn < b.EndDefault {
				b.EndDefault = *s.EndsOn
			}
			if s.StartsOn > b.Today {
				// Not started: ending it today removes it.
				b.EndDefault = b.Today
			}
		}
	case do == views.DoEndReduced:
		for i, rate := range view.ReducedRates {
			if strconv.FormatInt(rate.ID, 10) == r.Form.Get("rate") && !rate.Over {
				b.PickedRate = &view.ReducedRates[i]
			}
		}
	case do == views.DoCancelInvoice || do == views.DoWriteOffInvoice:
		for _, inv := range view.Invoices {
			if strconv.FormatInt(inv.ID, 10) == r.Form.Get("invoice") && inv.Open > 0 {
				b.PickedInvoice = &inv
			}
		}
		if b.PickedInvoice == nil && b.Problem == "" {
			b.Problem = i18n.T(ctx).NothingOwedOn
		}
	}
	return nil
}
