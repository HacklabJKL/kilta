// Package i18n holds every word the pages show, in Finnish and English.
//
// Messages are plain Go values rather than translation files: the compiler
// checks every use, the editor completes them, and plurals are functions. A
// test fails if a language leaves a message empty, so a forgotten translation
// cannot ship.
//
// Only pages are translated. The API speaks English and never changes its
// wording by language: door controllers and scripts should not parse Finnish.
package i18n

import (
	"context"
	"net/http"
	"strings"
	"time"

	"golang.org/x/text/language"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Lang is a language Kilta speaks.
type Lang string

const (
	Finnish Lang = "fi"
	English Lang = "en"
)

// Languages in the order the language switch shows them.
var Languages = []Lang{Finnish, English}

var catalog = map[Lang]*Messages{Finnish: &fi, English: &en}

// Messages is every piece of text on the pages.
type Messages struct {
	LanguageName string // in the language itself, for the switch

	// Navigation and layout
	Members string
	MyPage  string
	SignIn  string
	SignOut string
	APIDocs string

	// Signing in
	NotLinkedTitle string
	NotLinkedBody  string // ask the board to link this ID
	YourID         string
	RolesAtSignIn  string
	NoRoles        string
	ExpiredTitle   string
	ExpiredBody    string
	SignInAgain    string
	SignedOutTitle string
	SignedOutBody  string
	FailedTitle    string
	FailedBody     string
	NotSetUpTitle  string // the lab has no sign-in yet
	NotSetUpBody   string

	// Member list
	FeesPerMonth string
	InDebt       string
	Outstanding  string
	NoMembers    string
	Name         string
	Reference    string
	Fee          string
	Balance      string
	MonthsOwed   string
	ChargedTo    string

	// Member page
	AllMembers      string
	Joined          func(on string) string
	OldReference    func(ref string) string
	ChargedTotal    string
	PaidTotal       string
	Ledger          string
	NoLedgerEntries string
	Date            string
	Kind            string
	Description     string
	Amount          string
	EntryKind       func(kind string) string // "debit" or "credit"
	Invoices        string
	Invoice         string
	Due             string
	Open            string
	InvoicePaid     string
	Status          func(membership.Status) string

	// Formats
	Months [12]string // nominative month names

	// Import
	Import               string
	ImportIntro          string
	ImportFiles          string
	ImportStatusFor      string // the status every member file is imported with
	ImportStatusHelp     string
	ImportReviewFiles    string
	ImportAccepted       string
	ImportKind           func(kind string) string // what each kind of file is
	ImportBankNote       string
	ImportNoFiles        string
	ImportTooMany        func(max int) string
	ImportReviewTitle    func(files int) string
	ImportNotRecognised  string
	ImportReason         func(importer.Reason) string
	ImportReady          string
	ImportToCheck        string
	ImportBlocked        string
	ImportAlready        string
	ImportTick           string
	ImportDetails        string
	ImportStatus         string
	ImportFirstNames     string
	ImportLastName       string
	ImportEndMonth       string // when a paused, unpaid or former member's membership ended
	ImportFile           string
	ImportFeeNow         string
	ImportFeeFrom        func(fee, month string) string
	ImportEmail          string
	ImportLanguageTown   string
	ImportLedgerCounts   func(charges, payments, adjustments int) string
	ImportDoorKeys       string
	ImportEntries        func(n int) string
	ImportEntryKind      func(registry.EntryKind) string
	ImportButton         string
	ImportReviewAgain    string
	ImportStartOver      string
	ImportResultTitle    func(ok, total int) string
	ImportNothingTicked  string
	ImportDone           func(member int64, entries int, balance string) string
	ImportAlreadyDone    string
	ImportOpenMember     string
	ImportMore           string
	ImportIssue          func(registry.Issue) string
	ImportFeeName        string                          // the recurring charge an import creates, in the lab's books
	ImportPaymentWord    string                          // a payment line without a note
	ImportAdjustmentWord string                          // an adjustment without a note
	ImportDoorFeeName    string                          // the door access part of a fee, in the lab's books
	ImportDoorSummary    func(door, keysOnly int) string // who gets door access, and who has keys without it
	ImportFeeClass       func(registry.FeeClass) string
	ImportDoor           string                          // door access
	ImportDoorFrom       func(from, until string) string // until is empty while it lasts
	ImportNoDoor         string
	// Door access
	DoorAccess         string
	Credentials        string
	NoCredentials      string
	CredentialKind     func(kind string) string // ssh, nfc, phone, mxid
	CredentialValue    string
	CredentialLabel    string
	CredentialState    string
	CredentialActive   string
	CredentialInactive string
	Deactivate         string
	AddCredential      string
	Capabilities       string
	NoCapabilities     string
	Capability         string
	GrantedOn          string
	RevokedOn          string
	Grant              string
	Revoke             string
	DoorError          func(code string) string // why a change was refused
	NoDoorUnlock       string                   // has credentials but no door.unlock today
}

// For returns the messages in a language, Finnish if it is not one we have.
func For(l Lang) *Messages {
	if m, ok := catalog[l]; ok {
		return m
	}
	return &fi
}

type ctxKey struct{}

// T is the messages for the request's language.
func T(ctx context.Context) *Messages { return For(FromContext(ctx)) }

// FromContext is the request's language.
func FromContext(ctx context.Context) Lang {
	if l, ok := ctx.Value(ctxKey{}).(Lang); ok {
		return l
	}
	return Finnish
}

// WithLang puts a language in a context.
func WithLang(ctx context.Context, l Lang) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// CookieName holds a language someone picked with the switch.
const CookieName = "lang"

var matcher = language.NewMatcher([]language.Tag{language.Finnish, language.English})

// Choose picks the language for a request: what the person picked with the
// switch, else what their browser asks for, else the lab's default.
//
// TODO: once sign-in exists, a signed-in member's own language comes first.
func Choose(r *http.Request, labDefault Lang) Lang {
	if c, err := r.Cookie(CookieName); err == nil {
		if _, ok := catalog[Lang(c.Value)]; ok {
			return Lang(c.Value)
		}
	}
	if accept := r.Header.Get("Accept-Language"); accept != "" {
		tags, _, err := language.ParseAcceptLanguage(accept)
		if err == nil && len(tags) > 0 {
			_, index, confidence := matcher.Match(tags...)
			if confidence >= language.High {
				return Languages[index]
			}
		}
	}
	return labDefault
}

// Money formats an amount the way the language writes it: "-1 234,50" in
// Finnish, "-1,234.50" in English. Without a currency sign, for tables.
func Money(ctx context.Context, c money.Cents) string {
	group, decimal := ",", "."
	if FromContext(ctx) == Finnish {
		group, decimal = " ", ","
	}
	s := c.String() // "-1234.50"
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "−", s[1:] // a real minus sign
	}
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(r)
	}
	return sign + b.String() + decimal + frac
}

// Date formats a date: "15.1.2026" in Finnish, "15 Jan 2026" in English.
func Date(ctx context.Context, d date.Date) string {
	if d == "" {
		return ""
	}
	t := d.Time()
	if FromContext(ctx) == Finnish {
		return t.Format("2.1.2006")
	}
	return t.Format("2 Jan 2006")
}

// Period names a billing month: "maaliskuu 2026", "March 2026".
func Period(ctx context.Context, p date.Period) string {
	if p == "" {
		return ""
	}
	t := p.Time()
	return T(ctx).Months[t.Month()-time.January] + " " + t.Format("2006")
}
