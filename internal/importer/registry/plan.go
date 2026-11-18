package registry

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
	"github.com/HacklabJKL/kilta/internal/sshkey"
)

// Source marks the journal entries an import wrote; each entry's source id
// says which line of which member's file it is.
const Source = "registry"

// ChangeAction is the member_change action that records an import.
const ChangeAction = "import.registry"

// DoorCapability is what a fee with door access grants.
const DoorCapability = "door.unlock"

// Statuses a file can be imported with, in the order the page offers them.
// The registry kept status as the directory a file was in, so the files do
// not say; a person chooses.
var Statuses = []membership.Status{
	membership.Active, membership.Paused, membership.Unpaid, membership.Former, membership.Applicant,
}

// endReasons is why a closed interval ended, by status, in the words
// membership.StatusOf reads back.
var endReasons = map[membership.Status]string{
	membership.Paused: "paused",
	membership.Unpaid: "unpaid",
	membership.Former: "resigned",
}

// EntryKind is what a ledger line of the file becomes.
type EntryKind string

const (
	// A negative line on the 1st of a month: what the old accrual wrote.
	Charge EntryKind = "charge"
	// A positive line: money the member paid.
	Payment EntryKind = "payment"
	// Any other negative line: a person's correction, kept as one rather
	// than reinterpreted.
	Adjustment EntryKind = "adjustment"
)

// Entry is one line of the file as it will be posted.
type Entry struct {
	Line
	Kind EntryKind
	// Which line of which file, for the journal: the member id, the date,
	// the amount, and which of the file's lines with that date and amount.
	// Stable however the file's other lines change.
	SourceID string
}

// Key is an SSH public key, stored as a credential. Door access is not
// granted with it: that is a privilege the board gives by hand.
type Key struct {
	Value string // "<type> <base64>", without the comment
	Label string
}

// Overrides are what a person corrected on the review page.
type Overrides struct {
	FirstNames, LastName *string
	Status               *membership.Status
	// The month membership ended, "2026-03", for a member who is not
	// active. Empty for the default.
	EndMonth string
}

// Plan says exactly what importing one file would write.
type Plan struct {
	FileName string
	Data     []byte
	SHA256   string

	ID           int64
	Reference    string // derived from the id
	OldReference string // the file's own, when it differs; kept as an alias
	FirstNames   string
	LastName     string
	Nick, Email  string
	Language     string // "fi", "en" or empty for the lab's default
	Municipality string
	JoinedOn     *date.Date
	Status       membership.Status
	EndMonth     date.Period // the month membership ended, if it has
	FileJoinedOn *date.Date  // the file's date line, whatever the status
	Fee          money.Cents // the fee from FeeFrom on
	FeeFrom      date.Period
	HasFee       bool
	FeeClass     FeeClass
	// The recurring charges Fee becomes from FeeFrom on: the basic
	// membership and, for a fee with door access, the door on its own.
	FeeCharges []FeeCharge
	// Door access (door.unlock) for a fee that pays for it: granted from
	// DoorFrom and, for a membership that has ended, revoked on DoorUntil.
	Door          bool
	DoorFrom      date.Date
	DoorUntil     *date.Date
	Entries       []Entry
	Keys          []Key
	Balance       money.Cents // the sum of the file's ledger
	FirstCharge   date.Period
	LastCharge    date.Period
	ChargeCount   int
	PaymentCount  int
	AdjustedCount int

	// The member is in already, from this same file: nothing to do.
	AlreadyImported bool
	// What stops the import. Empty means it can go ahead.
	Blockers []Issue
	// What a person should look at first.
	Warnings []Issue
	// What the import does, for the record.
	Notes []Issue
}

// Importable reports whether the plan can be applied.
func (p *Plan) Importable() bool { return len(p.Blockers) == 0 && !p.AlreadyImported }

// EndedOn is the last day of membership, for a member who is not active:
// the last day of EndMonth.
func (p *Plan) EndedOn() *date.Date {
	if p.EndMonth == "" {
		return nil
	}
	d := date.DaysAfter(date.AddMonths(p.EndMonth, 1), -1)
	return &d
}

// Intervals is the membership the plan records.
//
// Active: open from the join date. Paused, unpaid and former: from the join
// date to the end of EndMonth, by default the last month the file charged,
// because the old registry stopped charging when it moved the file. An
// applicant has none, so is never charged and never let in.
func (p *Plan) Intervals() []membership.Interval {
	if p.JoinedOn == nil || p.Status == membership.Applicant {
		return nil
	}
	if p.Status == membership.Active {
		return []membership.Interval{{StartedOn: *p.JoinedOn, Reason: "joined"}}
	}
	return []membership.Interval{{StartedOn: *p.JoinedOn, EndedOn: p.EndedOn(), Reason: endReasons[p.Status]}}
}

func (p *Plan) block(i Issue) { p.Blockers = append(p.Blockers, i) }
func (p *Plan) warn(i Issue)  { p.Warnings = append(p.Warnings, i) }

var monthRE = regexp.MustCompile(`^\d{4}-\d{2}$`)

// PlanFile reads one member file and plans its import against the database
// as it is now. status is the status chosen for the whole upload; overrides
// are a person's corrections to this file.
//
// What it refuses rather than guesses at:
//
//   - A file with problems, no id, no join date or no fee.
//   - An id that is taken. Importing only creates: a member already imported
//     from this same file is "already imported", from a different version
//     of it refused.
//   - A reference, the derived one or the file's own, that another member
//     has.
//   - Two charges in one month: the books hold one per period, and merging
//     them would change the balance.
//   - An SSH key another member holds.
//
// SSH keys are stored for every status, but door access (door.unlock) is
// never granted by an import: it is a privilege the board gives particular
// members by hand, often with a fee of its own.
func PlanFile(ctx context.Context, q *labdb.Queries, name string, data []byte, status membership.Status, today date.Date, o Overrides) (Plan, error) {
	f := Parse(name, data, today)
	sum := sha256.Sum256(data)
	p := Plan{
		FileName: name, Data: data, SHA256: hex.EncodeToString(sum[:]),
		ID: f.ID, Nick: f.Nick, Email: f.Email, Municipality: f.Town,
		FileJoinedOn: f.JoinedOn, Balance: f.Balance(), Status: status,
	}
	p.Blockers = append(p.Blockers, f.Problems...)
	if o.Status != nil {
		p.Status = *o.Status
	}

	p.FirstNames, p.LastName = SplitName(name)
	if o.FirstNames != nil {
		p.FirstNames = strings.TrimSpace(*o.FirstNames)
	}
	if o.LastName != nil {
		p.LastName = strings.TrimSpace(*o.LastName)
	}
	switch {
	case p.FirstNames == "" && p.LastName == "":
		p.block(Issue{Code: NoName})
	case p.FirstNames == "" || p.LastName == "":
		p.warn(Issue{Code: OnlyOneName})
	}

	switch f.Lang {
	case "fi", "en":
		p.Language = f.Lang
	case "":
	default:
		p.warn(Issue{Code: UnknownLanguage, Text: f.Lang})
	}

	// An applicant has not joined: the file's date stays in the notes.
	if p.Status != membership.Applicant {
		p.JoinedOn = f.JoinedOn
	}
	if f.JoinedOn == nil && !hasCode(f.Problems, BadJoinDate) {
		p.block(Issue{Code: NoJoinDate})
	}
	if len(f.Fees) == 0 && !hasCode(f.Problems, BadFee) {
		p.block(Issue{Code: NoFee})
	}

	exists := false
	if f.ID == 0 {
		if !hasCode(f.Problems, BadID) {
			p.block(Issue{Code: NoID})
		}
	} else {
		n, err := q.ImportMemberExists(ctx, f.ID)
		if err != nil {
			return p, err
		}
		exists = n != 0
		p.Reference = reference.ForMember(f.ID)
		if f.Ref == "" {
			p.warn(Issue{Code: NoRefLine, Text: p.Reference})
		} else if old := reference.Normalise(f.Ref); old != p.Reference {
			p.OldReference = old
			holder, err := q.ImportReferenceHolder(ctx, optional(old))
			if err != nil {
				return p, err
			}
			if holder != 0 && holder != f.ID {
				p.block(Issue{Code: OldReferenceTaken, Text: old, Member: holder})
			}
		}
		if !exists {
			holder, err := q.ImportReferenceHolder(ctx, optional(p.Reference))
			if err != nil {
				return p, err
			}
			if holder != 0 {
				p.block(Issue{Code: ReferenceTaken, Text: p.Reference, Member: holder})
			}
		}
	}

	p.Entries = classify(f)
	seen := map[date.Period]bool{}
	var charged []date.Period
	for _, e := range p.Entries {
		switch e.Kind {
		case Charge:
			p.ChargeCount++
			if seen[e.Date] {
				p.block(Issue{Code: TwoCharges, Date: e.Date})
			}
			seen[e.Date] = true
			charged = append(charged, e.Date)
		case Payment:
			p.PaymentCount++
		case Adjustment:
			p.AdjustedCount++
		}
	}
	slices.Sort(charged)
	if len(charged) > 0 {
		p.FirstCharge, p.LastCharge = charged[0], charged[len(charged)-1]
	}
	if p.AdjustedCount > 0 {
		p.warn(Issue{Code: Adjustments, N: p.AdjustedCount})
	}

	if exists {
		imported, err := q.ImportWasImported(ctx, labdb.ImportWasImportedParams{MemberID: f.ID, Action: ChangeAction})
		if err != nil {
			return p, err
		}
		if imported == 0 {
			p.block(Issue{Code: IDTaken, Member: f.ID})
		} else {
			same, err := sameEntries(ctx, q, f.ID, p.Entries)
			if err != nil {
				return p, err
			}
			if same {
				p.AlreadyImported = true
			} else {
				p.block(Issue{Code: DifferentVersion, Member: f.ID})
			}
		}
	}

	// The fee line says what the fee is now, not when it last changed, and
	// it may have changed many times. So the current fee applies from the
	// first month the file has not charged, and past months keep what the
	// file charged.
	if f.JoinedOn != nil && len(f.Fees) > 0 {
		p.Fee, _ = FeeOn(f.Fees, today)
		p.HasFee = true
		p.FeeFrom = date.NextPeriod(*f.JoinedOn)
		if p.LastCharge != "" {
			p.FeeFrom = date.NextPeriod(p.LastCharge)
		}
		p.FeeClass = ClassOf(p.Fee)
		if on, then := laterChange(f.Fees, today); on != "" {
			// What the fee is for after it changes is anyone's guess.
			p.FeeClass = Unclassified
			p.warn(Issue{Code: FeeChangesLater, Date: on, Amount: then})
		} else if p.FeeClass == Unclassified {
			p.warn(Issue{Code: OddFee, Amount: p.Fee})
		}
		if len(f.Fees) > 1 {
			p.warn(Issue{Code: SeveralFees, N: len(f.Fees), Amount: p.Fee})
		}
		p.FeeCharges = split(p.Fee, p.FeeClass)
	}

	if endReasons[p.Status] != "" && f.JoinedOn != nil {
		switch {
		case o.EndMonth != "":
			if !monthRE.MatchString(o.EndMonth) {
				p.block(Issue{Code: BadEndMonth, Text: clip(o.EndMonth, 20)})
				break
			}
			d, err := date.Parse(o.EndMonth + "-01")
			if err != nil {
				p.block(Issue{Code: BadEndMonth, Text: o.EndMonth})
				break
			}
			p.EndMonth = d
		case p.LastCharge != "":
			p.EndMonth = p.LastCharge
		default:
			p.EndMonth = date.PeriodOf(*f.JoinedOn)
		}
		if p.EndMonth != "" {
			if p.EndMonth < date.PeriodOf(*f.JoinedOn) {
				p.block(Issue{Code: EndBeforeJoin})
			} else if p.LastCharge != "" && p.EndMonth < p.LastCharge {
				p.warn(Issue{Code: ChargedAfterEnd, Date: p.LastCharge})
			}
		}
	}

	for _, raw := range f.Keys {
		key, ok := sshkey.Normalise(raw)
		if !ok {
			p.warn(Issue{Code: NotAKey, Text: clip(raw, 30)})
			continue
		}
		if slices.ContainsFunc(p.Keys, func(k Key) bool { return k.Value == key }) {
			continue
		}
		holder, err := q.ImportTokenHolder(ctx, labdb.ImportTokenHolderParams{Kind: "ssh", Value: key})
		if err != nil {
			return p, err
		}
		if holder != 0 && holder != f.ID {
			p.block(Issue{Code: KeyTaken, Member: holder})
		}
		p.Keys = append(p.Keys, Key{Value: key, Label: f.KeyName})
	}
	// A fee of 15 or 20 € pays for the door, so door access comes with it,
	// from when the file shows the member paying that fee. When membership
	// has ended, so has door access: coming back does not bring it back,
	// the board grants it again.
	if p.FeeClass.Door() {
		from := doorSince(p.Entries, p.Fee, p.FeeFrom)
		until := (*date.Date)(nil)
		if end := p.EndedOn(); end != nil {
			d := date.DaysAfter(*end, 1)
			until = &d
		}
		if until == nil || from <= *until {
			p.Door, p.DoorFrom, p.DoorUntil = true, from, until
			p.Notes = append(p.Notes, Issue{Code: DoorGranted, Date: from, Until: until})
		}
	}
	if len(p.Keys) > 0 && !p.Door {
		p.Notes = append(p.Notes, Issue{Code: DoorByHand, N: len(p.Keys)})
	}
	if len(f.Unknown) > 0 {
		lines := make([]string, len(f.Unknown))
		for i, u := range f.Unknown {
			lines[i] = clip(u, 40)
		}
		p.warn(Issue{Code: UnknownLines, Text: strings.Join(lines, "; ")})
	}

	if f.JoinedOn != nil && !hasCode(p.Blockers, TwoCharges) {
		// Months the old registry skipped before its last charge. No price
		// is known for them, so they are never charged.
		if p.LastCharge != "" {
			var skipped []date.Period
			for _, m := range date.PeriodsBetween(date.NextPeriod(*f.JoinedOn), p.LastCharge) {
				if !seen[m] {
					skipped = append(skipped, m)
				}
			}
			if len(skipped) > 0 {
				p.warn(Issue{Code: SkippedMonths, Months: skipped})
			}
		}
		// Months after the last charge, up to today: the next accrual
		// charges them at the current fee.
		if p.HasFee {
			planned := membership.PlanCharges(p.Intervals(), []membership.Recurring{{
				ID: 1, Amount: p.Fee, EveryMonths: 1, StartsOn: p.FeeFrom,
			}}, today, nil)
			if len(planned) > 0 {
				i := Issue{Code: TrailingCharges}
				for _, c := range planned {
					i.Months = append(i.Months, c.Period)
					i.Amount += -c.Amount
				}
				p.warn(i)
			}
		}
	}

	if p.AlreadyImported {
		// Nothing will happen to it, so there is nothing to look at.
		p.Warnings, p.Notes = nil, nil
	}
	return p, nil
}

// classify says what each line of the file becomes, and gives it its
// source id.
func classify(f File) []Entry {
	out := make([]Entry, len(f.Lines))
	nth := map[string]int{}
	for i, l := range f.Lines {
		kind := Adjustment
		switch {
		case l.Amount > 0:
			kind = Payment
		case date.PeriodOf(l.Date) == l.Date:
			kind = Charge
		}
		key := fmt.Sprintf("%d/%s/%d", f.ID, l.Date, int64(l.Amount))
		nth[key]++
		out[i] = Entry{Line: l, Kind: kind, SourceID: fmt.Sprintf("%s/%d", key, nth[key])}
	}
	return out
}

// sameEntries reports whether what an earlier import of a member wrote is
// what the file has now. Entries posted since, by accrual or a bank import,
// have other sources and do not count.
func sameEntries(ctx context.Context, q *labdb.Queries, id int64, entries []Entry) (bool, error) {
	rows, err := q.ImportSourcedEntries(ctx, labdb.ImportSourcedEntriesParams{
		Source: optional(Source), MemberID: sql.NullInt64{Int64: id, Valid: true},
	})
	if err != nil {
		return false, err
	}
	stored := make([]string, len(rows))
	for i, r := range rows {
		kind := Adjustment
		switch {
		case r.IsCharge != 0:
			kind = Charge
		case r.AmountCents > 0:
			kind = Payment
		}
		stored[i] = fmt.Sprintf("%s %s %d", r.SourceID.String, kind, int64(r.AmountCents))
	}
	fromFile := make([]string, len(entries))
	for i, e := range entries {
		fromFile[i] = fmt.Sprintf("%s %s %d", e.SourceID, e.Kind, int64(e.Amount))
	}
	slices.Sort(stored)
	slices.Sort(fromFile)
	return slices.Equal(stored, fromFile), nil
}

// CheckBatch adds what only shows when files are imported together: two
// files with the same id, reference or SSH key. The later file is the one
// blocked.
func CheckBatch(plans []*Plan) {
	ids := map[int64]string{}
	refs := map[string]string{}
	keys := map[string]string{}
	for _, p := range plans {
		if p.AlreadyImported {
			continue
		}
		if p.ID != 0 {
			if other, ok := ids[p.ID]; ok {
				p.block(Issue{Code: SameIDInBatch, Text: other})
			} else {
				ids[p.ID] = p.FileName
			}
		}
		for _, ref := range []string{p.Reference, p.OldReference} {
			if ref == "" {
				continue
			}
			if other, ok := refs[ref]; ok && other != p.FileName {
				p.block(Issue{Code: SameRefInBatch, Text: other})
			} else {
				refs[ref] = p.FileName
			}
		}
		for _, k := range p.Keys {
			if other, ok := keys[k.Value]; ok && other != p.FileName {
				p.block(Issue{Code: SameKeyInBatch, Text: other})
			} else {
				keys[k.Value] = p.FileName
			}
		}
	}
}

func hasCode(issues []Issue, c IssueCode) bool {
	return slices.ContainsFunc(issues, func(i Issue) bool { return i.Code == c })
}

func optional(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// Tier is how a plan is listed for review: what needs a person comes first.
type Tier int

const (
	Blocked Tier = iota // cannot be imported
	Check               // can be, after a look at its warnings
	Ready               // nothing to look at
	Done                // already imported
)

// Tier says how the plan is listed.
func (p *Plan) Tier() Tier {
	switch {
	case len(p.Blockers) > 0:
		return Blocked
	case p.AlreadyImported:
		return Done
	case len(p.Warnings) > 0:
		return Check
	}
	return Ready
}
