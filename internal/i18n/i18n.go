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
	Account string // names the account menu when the sign-in gave no name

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
	NoMembers    string
	Name         string
	Reference    string
	Fee          string
	Balance      string

	// Member page
	AllMembers      string
	OldReference    func(ref string) string
	Ledger          string
	NoLedgerEntries string
	Date            string
	Kind            string
	Description     string
	Amount          string
	Invoices        string
	Invoice         string
	Due             string
	InvoicePaid     string
	Status          func(membership.Status) string

	// Formats
	Months [12]string // nominative month names

	// Member management
	FeeName            string // what a new membership fee is called on statements
	AddMember          string
	NewMember          string
	NewMemberHelp      string
	FirstNames         string
	LastName           string
	Nick               string
	Email              string
	Phone              string
	LanguageLabel      string
	LabDefault         string
	Municipality       string
	BirthYear          string
	Notes              string
	JoinedOn           string
	StatusLabel        string
	MonthlyFee         string
	FeeStartsOn        string
	Save               string
	EditDetails        string
	ChangeStatus       string
	StatusHelp         string
	ChangeFee          string
	FeeHelp            string
	FeeAmount          string
	EffectiveFrom      string
	WhichCharge        string
	Note               string
	RecordPayment      string
	PaymentPlaceholder string
	NoInvoice          string
	AdjustmentHelp     string // for the treasurer's other entry
	OtherAccount       string
	Reason             string
	History            string
	NoHistory          string
	When               string
	Who                string
	Action             func(action string) string // as recorded in member_change
	Every              func(months int64) string
	NotSaved           func(reason string) string
	ChangedMeanwhile   string
	BadAmount          func(input string) string
	BadDate            func(input string) string
	NotANumber         func(input string) string
	NameRequired       string
	PaymentPositive    string
	// Directory: the Access page and the member page's single sign-on section
	Access             string
	AccessIntro        string
	AccessAsAdmin      string // what a directory administrator may change
	AccessAsBoard      string // what the board may change
	DirectoryNotSetUp  string
	FindAccount        string
	FindAccountHint    string
	Search             string
	NoAccountsMatch    string
	Username           string
	Member             string
	NotLinked          string
	EmailNotVerified   string
	AccountDisabled    string
	InviteNotAccepted  string
	AddToGroup         func(group string) string
	RemoveFromGroup    func(group string) string
	NoSuchGroup        func(group string) string
	BoardTierNote      string
	NobodyInGroup      string
	InviteTitle        string
	InviteMemberHint   string // on the Access page: invite members from their own page
	InviteButton       string
	InviteHelp         string
	SameAsEmail        string
	ResendInvite       string
	SendPasswordReset  string
	RecentChanges      string
	ChangedAt          string
	ChangedBy          string
	Change             string
	ChangeText         func(action, target, group string) string
	SingleSignOn       string
	SSONotSetUp        string
	SSONoAccount       string
	MissingAccount     string
	MissingAccountBody string
	OtherIssuer        func(issuer string) string
	Unlink             string
	CandidatesIntro    string
	LinkToMember       string
	LinkByIDLabel      string
	Link               string
	SearchToLink       string
	AdminsOnly         string
	InGroup            string
	NotInGroup         string
	KeycloakFailed     func(err string) string
	MayNotManage       func(group string) string
	OnlyBoardLinks     string
	BadRequest         string
	FlashNotSetUp      string
	FlashNoAccount     string
	FlashAdded         func(user, group string) string
	FlashRemoved       func(user, group string) string
	FlashBadEmail      string
	FlashNamesRequired string
	FlashNoMember      string
	FlashAccountExists func(forMember bool) string
	FlashCreated       func(user string) string
	FlashEmailed       func(email string) string
	FlashGroups        func(groups string) string
	FlashButProblems   func(problems string) string
	ProblemLink        func(err string) string
	ProblemGroup       func(group, err string) string
	ProblemEmail       func(err string) string
	FlashResent        func(email string) string
	FlashNoEmail       func(user string) string
	FlashNotOurs       string // resending to an account in no listed group, linked to nobody
	FlashLinked        func(user string) string
	FlashAlreadyLinked string
	FlashNotAnID       string
	FlashUnlinked      string
	FlashWasNotLinked  string
	FlashNoSignIn      string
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
	// A credential a member sent in themselves, waiting for the board.
	CredentialPending  string
	Approve            string
	Reject             string
	Withdraw           string // a member taking back a credential they sent in
	CredentialsWaiting string // the board's list of members whose credentials wait
	// What a member sees of their own door access: never capability names.
	YourDoorAccess func(opens bool) string // in the summary: yes or no
	YourDoorLocked string                  // has credentials, but no door access
	NeedsApproval  string                  // above a member's form to send one in
	NoKindsTaken   string                  // the lab takes no kind of credential

	// The lab's settings
	Settings          string
	SettingsIntro     string
	General           string
	DefaultLanguage   string
	TimeZone          string
	TimeZoneHelp      string
	KindsTaken        string
	KindsHelp         string
	ProviderRoles     string
	ProviderRolesHelp string
	BoardRoles        string
	APIClients        string
	DoorRoles         string
	DoorRolesHelp     string
	MemberGroups      string
	BoardGroups       string
	AdminRoles        string
	GroupsHelp        string
	InviteHours       string
	Deployment        string
	DeploymentHelp    string
	Addresses         string
	Issuer            string
	SignInClient      string
	Scopes            string
	DirectoryClient   string
	NotSet            string
	Saved             string
	Setting           string
	Was               string
	Now               string
	OnlyAdminsChange  string                   // the board sees settings only administrators change
	SettingError      func(code string) string // why a setting was refused

	// The member page's summary and actions
	Summary             string
	Actions             string
	Overview            string
	MoneyGroup          string // the heading over the money actions
	MembershipGroup     string // the heading over the membership actions
	RecordPaymentByHand string
	GrantCapability     string
	Cancel              string
	OpenInvoices        string
	AllEntries          func(n int) string
	DoorSummary         func(active int, opens bool) string // active credentials; whether door.unlock is in force

	// Money: the summary. Never a signed balance: who owes whom, in words.
	Owes           string
	YouOwe         string
	PaidAhead      string
	YouPaidAhead   string
	AllPaid        string
	UnpaidSince    string
	PaidThrough    string
	PaidThroughEnd func(month string) string // in the summary: "November 2026", "marraskuun 2026 loppuun"
	PaidLabel      string                    // its label in the summary
	NextFee        string
	NextFeeOn      func(amount, day string) string
	FromCredit     string // the next fee is already paid from credit
	// Money: the members list
	OweMoney       string
	OwedToLab      string
	PaidAheadTotal string
	NotDueYet      string
	// Money: the statement. Lines name themselves; the balance after each
	// is said in words.
	OwesAfter       func(amount string) string
	AheadAfter      func(amount string) string
	PaidUp          string
	SinceJoining    func(charged, paid string) string
	PaymentReceived string
	DiscountLine    string
	WrittenOffLine  string
	CancelledLine   string
	RefundLine      string
	MovedTo         func(name string) string
	MovedFrom       func(name string) string
	UndoOf          func(title string) string
	CancelOf        func(title string) string
	Receipt         func(n string) string
	About           func(title string) string
	InvoiceNo       func(n string) string
	Unpaid          string
	UnpaidPart      func(amount string) string
	NoteUndone      func(day string) string
	NoteCancelled   func(day string) string
	NoteDiscount    func(amount, day string) string
	NoteWrittenOff  func(amount, day string) string
	NoteRefunded    func(amount, day string) string
	NoteMoved       func(name, day string) string
	// Money: actions on a line or an invoice
	RefundAction     string
	UndoAction       string
	WrongMember      string
	WithSelected     string
	CancelAction     string
	WriteOffAction   string
	DiscountAction   string
	SelectLine       func(title string) string
	StillToPay       string
	PayWithReference string
	// Money: the tasks those open
	TaskCancelFees      string
	CancelFeesHelp      string
	TaskWriteOffFees    string
	WriteOffFeesHelp    string
	TaskDiscount        string
	DiscountHelp        string
	DiscountEach        string
	EurosEach           string
	Percent             string
	TaskRefund          string
	RefundHelp          string
	AtMost              func(amount string) string
	TaskUndo            string
	UndoHelp            string
	TaskMove            string
	MoveHelp            string
	MoveTo              string
	TaskCancelInvoice   string
	CancelInvoiceHelp   string
	TaskWriteOffInvoice string
	WriteOffInvoiceHelp string
	TaskCharge          string
	ChargeHelp          string
	WhatFor             string
	ChargePlaceholder   string
	TaskOther           string
	TaskMatch           string
	MatchHelp           string
	NoUnmatched         string
	BankMessage         string
	ItIsTheirs          string
	Total               string
	ReceivedOn          string
	How                 string
	WhatItPays          string
	PaymentHelp         string
	// Money: why a task was refused
	PickFees       string
	PickPayment    string
	PickMember     string
	NothingOwedOn  string
	NothingLeft    string
	MoreThanLeft   func(amount string) string
	NotThisWay     string
	AlreadyMatched string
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

// Euros is an amount with the currency, the way the language writes it:
// "60,00 €" in Finnish, "€60.00" in English. For sentences and summaries;
// tables leave the sign out.
func Euros(ctx context.Context, c money.Cents) string {
	if FromContext(ctx) == Finnish {
		return Money(ctx, c) + " €"
	}
	if c < 0 {
		return "−€" + Money(ctx, -c)
	}
	return "€" + Money(ctx, c)
}

// Signed is an amount with its sign always written: "+280,00", "−20,00".
func Signed(ctx context.Context, c money.Cents) string {
	if c > 0 {
		return "+" + Money(ctx, c)
	}
	return Money(ctx, c)
}
