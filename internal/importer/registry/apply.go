package registry

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Words are the lab's own words for what the import writes into its books,
// in the lab's language.
type Words struct {
	Fee        string // the recurring charge: "Jäsenmaksu"
	Door       string // the door access part of a fee: "Kulkuoikeus"
	Payment    string // a payment line without a note of its own
	Adjustment string // an adjustment without a note of its own
}

// Outcome is what an import wrote.
type Outcome struct {
	MemberID int64
	Entries  int
	Balance  money.Cents
	Keys     int  // SSH keys stored
	Door     bool // granted door access
}

// ErrCheckFailed means the member as written did not match the file, and
// nothing was written.
var ErrCheckFailed = errors.New("import check failed")

// Apply writes a plan in one transaction, then checks the member against the
// file: the same number of ledger entries and the same balance to the cent.
// Any difference rolls the whole member back.
//
// In the lab's books:
//
//	charge      debit member receivables   credit membership income
//	adjustment  debit member receivables   credit membership income
//	payment     debit bank                 credit member receivables
//
// every entry marked with Source and the line's source id, so the same line
// can never be posted twice. Charges belong to a recurring charge of their
// own that covers the months the file charged, at zero: the amounts are the
// file's, and accrual never prices a month from it, so a month the file
// skipped stays uncharged. The current fee is a second recurring charge from
// the first month the file has not charged.
func Apply(ctx context.Context, db *sql.DB, p Plan, actor string, today date.Date, words Words) (Outcome, error) {
	if len(p.Blockers) > 0 {
		return Outcome{}, fmt.Errorf("%s cannot be imported: %s", p.FileName, p.Blockers[0].Code)
	}
	if p.AlreadyImported {
		return Outcome{}, fmt.Errorf("%s is already imported", p.FileName)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	q := labdb.New(tx)
	accounts, err := labdb.LoadAccounts(ctx, q)
	if err != nil {
		return Outcome{}, err
	}
	id := p.ID

	notes := fmt.Sprintf("Imported from registry file %s on %s by %s.", p.FileName, today, actor)
	if p.Status == membership.Applicant && p.FileJoinedOn != nil {
		notes += fmt.Sprintf(" The file's date was %s.", *p.FileJoinedOn)
	}
	if err := q.ImportCreateMember(ctx, labdb.ImportCreateMemberParams{
		ID: id, Reference: optional(p.Reference),
		FirstNames: optional(p.FirstNames), LastName: optional(p.LastName),
		Nick: optional(p.Nick), Email: optional(p.Email), Language: optional(p.Language),
		Municipality: optional(p.Municipality), JoinedOn: p.JoinedOn, Notes: optional(notes),
	}); err != nil {
		return Outcome{}, fmt.Errorf("creating member %d: %w", id, err)
	}
	for _, iv := range p.Intervals() {
		if err := q.AddInterval(ctx, labdb.AddIntervalParams{
			MemberID: id, StartedOn: iv.StartedOn, EndedOn: iv.EndedOn, Reason: optional(iv.Reason),
		}); err != nil {
			return Outcome{}, err
		}
	}

	var history int64
	if p.FirstCharge != "" {
		last := p.LastCharge
		history, err = q.AddRecurringCharge(ctx, labdb.AddRecurringChargeParams{
			MemberID: id, Name: words.Fee, AmountCents: 0, EveryMonths: 1,
			StartsOn: p.FirstCharge, EndsOn: &last,
			IncomeAccountID: accounts[ledger.MembershipIncome],
			Note:            optional("Charged by the old registry; each month's amount is the file's."),
		})
		if err != nil {
			return Outcome{}, err
		}
	}
	for _, c := range p.FeeCharges {
		name, note := words.Fee, "The fee in the old registry, from the first month it had not charged."
		if c.Part == DoorAccess {
			name, note = words.Door, "Door access, part of the old registry's fee, from the first month it had not charged."
		}
		if _, err := q.AddRecurringCharge(ctx, labdb.AddRecurringChargeParams{
			MemberID: id, Name: name, AmountCents: c.Amount, EveryMonths: 1, StartsOn: p.FeeFrom,
			IncomeAccountID: accounts[ledger.MembershipIncome], Note: optional(note),
		}); err != nil {
			return Outcome{}, err
		}
	}

	receivables := accounts[ledger.Receivables]
	for _, e := range p.Entries {
		entry := ledger.Entry{
			Date: e.Date, Source: Source, SourceID: e.SourceID, CreatedBy: actor,
		}
		switch e.Kind {
		case Charge:
			period := e.Date
			entry.Description = words.Fee + " " + string(period)
			if e.Note != "" {
				entry.Description += " (" + e.Note + ")"
			}
			entry.RecurringChargeID, entry.Period = history, &period
			entry.Lines = []ledger.Line{
				ledger.Debit(receivables, -e.Amount).For(id),
				ledger.Credit(accounts[ledger.MembershipIncome], -e.Amount),
			}
		case Adjustment:
			entry.Description = or(e.Note, words.Adjustment)
			entry.Lines = []ledger.Line{
				ledger.Debit(receivables, -e.Amount).For(id),
				ledger.Credit(accounts[ledger.MembershipIncome], -e.Amount),
			}
		case Payment:
			entry.Description = or(e.Note, words.Payment)
			entry.Counterparty = e.Note
			entry.Lines = []ledger.Line{
				ledger.Debit(accounts[ledger.Bank], e.Amount),
				ledger.Credit(receivables, e.Amount).For(id),
			}
		}
		if _, posted, err := labdb.Post(ctx, q, entry); err != nil {
			return Outcome{}, fmt.Errorf("posting %s: %w", e.SourceID, err)
		} else if !posted {
			return Outcome{}, fmt.Errorf("%w: %s was already in the books", ErrCheckFailed, e.SourceID)
		}
	}

	if p.OldReference != "" {
		if err := q.ImportAddPaymentAlias(ctx, labdb.ImportAddPaymentAliasParams{
			MemberID: id, Kind: "reference", Value: p.OldReference, Note: optional("Reference in the old registry"),
		}); err != nil {
			return Outcome{}, fmt.Errorf("keeping the old reference: %w", err)
		}
	}
	for _, k := range p.Keys {
		if err := q.ImportAddAccessToken(ctx, labdb.ImportAddAccessTokenParams{
			MemberID: id, Kind: "ssh", Value: k.Value, Label: optional(k.Label),
		}); err != nil {
			return Outcome{}, fmt.Errorf("adding an SSH key: %w", err)
		}
	}
	// Door access comes with a fee that pays for it, never with a key: it
	// is a privilege the board gives particular members.
	if p.Door {
		if err := q.ImportGrantCapability(ctx, labdb.ImportGrantCapabilityParams{
			MemberID: id, Capability: DoorCapability, GrantedOn: p.DoorFrom, RevokedOn: p.DoorUntil,
		}); err != nil {
			return Outcome{}, err
		}
	}

	detail, err := json.Marshal(changeDetail{
		File: p.FileName, SHA256: p.SHA256, Status: p.Status, EndedOn: p.EndedOn(),
		FirstNames: p.FirstNames, LastName: p.LastName,
		Entries: len(p.Entries), BalanceCents: p.Balance, SSHKeys: len(p.Keys),
		FeeClass: p.FeeClass, DoorFrom: doorFrom(p), DoorUntil: p.DoorUntil,
		OldReference: p.OldReference,
	})
	if err != nil {
		return Outcome{}, err
	}
	if err := q.ImportRecordChange(ctx, labdb.ImportRecordChangeParams{
		Actor: actor, MemberID: id, Action: ChangeAction, Detail: optional(string(detail)),
	}); err != nil {
		return Outcome{}, err
	}

	got, err := q.ImportReceivableTotals(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		return Outcome{}, err
	}
	if got.Lines != int64(len(p.Entries)) || got.BalanceCents != p.Balance {
		return Outcome{}, fmt.Errorf("%w for %s: the file has %d entries and a balance of %s, the books %d and %s; nothing was written",
			ErrCheckFailed, p.FileName, len(p.Entries), p.Balance, got.Lines, got.BalanceCents)
	}
	if err := tx.Commit(); err != nil {
		return Outcome{}, err
	}
	return Outcome{MemberID: id, Entries: len(p.Entries), Balance: p.Balance, Keys: len(p.Keys), Door: p.Door}, nil
}

// changeDetail is what member_change records about an import.
type changeDetail struct {
	File         string            `json:"file"`
	SHA256       string            `json:"sha256"`
	Status       membership.Status `json:"status"`
	EndedOn      *date.Date        `json:"ended_on,omitempty"`
	FirstNames   string            `json:"first_names,omitempty"`
	LastName     string            `json:"last_name,omitempty"`
	Entries      int               `json:"entries"`
	BalanceCents money.Cents       `json:"balance_cents"`
	SSHKeys      int               `json:"ssh_keys,omitempty"`
	FeeClass     FeeClass          `json:"fee_class,omitempty"`
	DoorFrom     *date.Date        `json:"door_from,omitempty"`
	DoorUntil    *date.Date        `json:"door_until,omitempty"`
	OldReference string            `json:"old_reference,omitempty"`
}

func doorFrom(p Plan) *date.Date {
	if !p.Door {
		return nil
	}
	return &p.DoorFrom
}

func or(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}
