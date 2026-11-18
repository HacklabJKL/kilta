package i18n

// Finance: the bank account as a whole, bank and Epassi files on the Import
// page, and payments nobody has matched. Kept apart from Messages so these
// pages grow without touching everyone else's; TestEveryLanguageHasEveryMessage
// checks this catalog too.

import (
	"context"
	"fmt"
	"strings"

	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
)

// FinanceMessages is the text of the finance pages.
type FinanceMessages struct {
	Finance       string // the navigation link and page title
	Report        string
	Transactions  string
	Suspense      string // payments nobody has matched
	NoData        string
	BalanceOn     func(day string) string
	Income        string
	Spending      string
	Net           string
	Category      string
	Count         string
	Total         string
	Uncategorised string
	None          string
	Covers        func(from, to string) string // the transactions a year has

	RecordedBalances     string
	RecordedBalancesHelp string
	NoRecordedBalances   string
	Day                  string
	BalanceAmount        string
	Record               string
	Remove               string
	Check                string
	Matches              string
	OffBy                func(amount string) string
	BadBalance           string

	CreditFromIs    func(day string) string
	CreditFromUnset string
	BusinessIDIs    func(id string) string

	AllYears       string
	AllCategories  string
	Counterparty   string
	Member         string
	InSuspense     string
	NotCredited    string
	NoTransactions string

	SuspenseIntro   string
	NoSuspense      string
	Suggested       func(name string) string
	AssignMember    string
	AssignInvoice   string
	Assign          string
	NotAMember      string
	NotAMemberHelp  string
	SuspenseProblem func(err string) string

	// The Import page.
	KindJournal       string
	KindEpassi        string
	BankFiles         string
	BankTick          string
	CreditFromLabel   string
	CreditFromHelp    func(suggested string) string
	CreditFromSet     func(day string) string
	Rows              func(total, fresh, known int) string
	InOut             func(in, out string) string
	Recategorised     func(n int) string
	NewCategories     func(names []string) string
	PaymentsHeading   string
	Posting           func(finance.Posting) string
	EpassiTotals      func(n int, gross, net, fee string) string
	Skipped           func(n int) string
	MissingRows       string
	Issue             func(finance.Issue) string
	HolviProblem      func(holvi.Problem) string
	EpassiProblem     func(epassi.Problem) string
	RegistryPaidAfter func(day string) string
	JournalDone       func(added, recategorised, posted, suspense int) string
	EpassiDone        func(posted, suspense, already int) string

	// What imports write into the lab's books, in the lab's language.
	BankPaymentWord   string
	EpassiPaymentWord string
	EpassiPayoutWord  string
}

var financeCatalog = map[Lang]*FinanceMessages{Finnish: &fiFinance, English: &enFinance}

// F is the finance messages for the request's language.
func F(ctx context.Context) *FinanceMessages { return FinanceFor(FromContext(ctx)) }

// FinanceFor returns the finance messages in a language, Finnish if it is
// not one we have.
func FinanceFor(l Lang) *FinanceMessages {
	if m, ok := financeCatalog[l]; ok {
		return m
	}
	return &fiFinance
}

func financeIssueFI(i finance.Issue) string {
	switch i.Code {
	case finance.OtherBusiness:
		return "Tiedosto on toisen Y-tunnuksen kirjanpitoa. Tämän labin tunnus on " + i.Text + "."
	case finance.NoCreditFrom:
		return "Valitse ensin päivä, josta alkaen maksut hyvitetään jäsenille, ja tarkista uudelleen."
	case finance.CreditFromTooEarly:
		return "Päivän on oltava rekisteristä tuodun viimeisen maksun (" + dmy(string(i.Date)) + ") jälkeen."
	case finance.FileProblems:
		return fmt.Sprintf("Tiedostossa on %d virhettä.", i.N)
	case finance.Missing:
		return fmt.Sprintf("%d jo tallennettua tapahtumaa tältä ajalta puuttuu tiedostosta.", i.N)
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s ennen %s tallennetaan vain talousnäkymää varten, koska rekisteri on jo hyvittänyt ne.", i.N, plural(i.N, "maksu", "maksua"), dmy(string(i.Date)))
	}
	return string(i.Code)
}

func financeIssueEN(i finance.Issue) string {
	switch i.Code {
	case finance.OtherBusiness:
		return "This file is another Business ID's books. This lab's is " + i.Text + "."
	case finance.NoCreditFrom:
		return "First choose the day from which payments credit members, and review again."
	case finance.CreditFromTooEarly:
		return "The day must come after the last payment imported from the registry (" + dmy(string(i.Date)) + ")."
	case finance.FileProblems:
		return fmt.Sprintf("The file has %d %s.", i.N, plural(i.N, "problem", "problems"))
	case finance.Missing:
		return fmt.Sprintf("%d %s already stored for this period %s missing from the file.", i.N, plural(i.N, "transaction", "transactions"), plural(i.N, "is", "are"))
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s before %s %s stored for the finance view only: the registry has credited %s.", i.N, plural(i.N, "payment", "payments"), dmy(string(i.Date)), plural(i.N, "is", "are"), plural(i.N, "it", "them"))
	}
	return string(i.Code)
}

func holviProblemFI(p holvi.Problem) string {
	switch p.Code {
	case holvi.NoBusinessID:
		return "Y-tunnus puuttuu."
	case holvi.NoPeriod:
		return "Ajanjakso puuttuu."
	case holvi.NoDate:
		return fmt.Sprintf("Rivi %d: ei päivämäärää.", p.Row)
	case holvi.BadAmount:
		return fmt.Sprintf("Rivi %d: summaa ei voi lukea: %s", p.Row, p.Text)
	case holvi.WrongSign:
		return fmt.Sprintf("Rivi %d: summan etumerkki ei sovi tyyppiin %s.", p.Row, p.Text)
	case holvi.OutsidePeriod:
		return fmt.Sprintf("Rivi %d: päivä %s on ajanjakson ulkopuolella.", p.Row, dmy(p.Text))
	}
	return string(p.Code)
}

func holviProblemEN(p holvi.Problem) string {
	switch p.Code {
	case holvi.NoBusinessID:
		return "No Business ID."
	case holvi.NoPeriod:
		return "No period."
	case holvi.NoDate:
		return fmt.Sprintf("Row %d: no date.", p.Row)
	case holvi.BadAmount:
		return fmt.Sprintf("Row %d: the amount cannot be read: %s", p.Row, p.Text)
	case holvi.WrongSign:
		return fmt.Sprintf("Row %d: the amount's sign does not fit the type %s.", p.Row, p.Text)
	case holvi.OutsidePeriod:
		return fmt.Sprintf("Row %d: %s is outside the period.", p.Row, dmy(p.Text))
	}
	return string(p.Code)
}

func epassiProblemFI(p epassi.Problem) string {
	switch p.Code {
	case epassi.NoID:
		return fmt.Sprintf("Rivi %d: ei veloituksen tunnusta.", p.Row)
	case epassi.BadAmount:
		return fmt.Sprintf("Rivi %d: summaa ei voi lukea: %s", p.Row, p.Text)
	case epassi.NotPositive:
		return fmt.Sprintf("Rivi %d: summa ei ole positiivinen: %s", p.Row, p.Text)
	case epassi.SameIDTwice:
		return fmt.Sprintf("Rivi %d: sama veloituksen tunnus kahdesti: %s", p.Row, p.Text)
	}
	return string(p.Code)
}

func epassiProblemEN(p epassi.Problem) string {
	switch p.Code {
	case epassi.NoID:
		return fmt.Sprintf("Row %d: no payment id.", p.Row)
	case epassi.BadAmount:
		return fmt.Sprintf("Row %d: the amount cannot be read: %s", p.Row, p.Text)
	case epassi.NotPositive:
		return fmt.Sprintf("Row %d: the amount is not positive: %s", p.Row, p.Text)
	case epassi.SameIDTwice:
		return fmt.Sprintf("Row %d: the same payment id twice: %s", p.Row, p.Text)
	}
	return string(p.Code)
}

// dmy writes an ISO day the Finnish way, which both languages' pages use
// in running text: 31.12.2025.
func dmy(iso string) string {
	y, rest, ok := strings.Cut(iso, "-")
	m, d, ok2 := strings.Cut(rest, "-")
	if !ok || !ok2 {
		return iso
	}
	return strings.TrimLeft(d, "0") + "." + strings.TrimLeft(m, "0") + "." + y
}

var fiFinance = FinanceMessages{
	Finance:       "Talous",
	Report:        "Raportti",
	Transactions:  "Tapahtumat",
	Suspense:      "Kohdistamattomat",
	NoData:        "Pankkitapahtumia ei ole vielä tuotu. Tuo Holvin kirjanpitopäiväkirja Tuonti-sivulla.",
	BalanceOn:     func(day string) string { return "Saldo " + day },
	Income:        "Tulot",
	Spending:      "Menot",
	Net:           "Tulos",
	Category:      "Luokka",
	Count:         "Kpl",
	Total:         "Yhteensä",
	Uncategorised: "Luokittelematon",
	None:          "Ei yhtään.",
	Covers:        func(from, to string) string { return "Tapahtumat " + from + "–" + to },

	RecordedBalances:     "Kirjatut saldot",
	RecordedBalancesHelp: "Kirjaa pankin ilmoittama saldo jonkin päivän lopussa (esim. 31.12.). Muut saldot lasketaan lähimmästä kirjatusta ja välissä olevista tapahtumista, ja kukin kirjattu saldo tarkistetaan edellistä vasten.",
	NoRecordedBalances:   "Saldoja ei ole vielä kirjattu.",
	Day:                  "Päivä",
	BalanceAmount:        "Saldo (€)",
	Record:               "Kirjaa",
	Remove:               "Poista",
	Check:                "Tarkistus",
	Matches:              "täsmää",
	OffBy:                func(amount string) string { return "ero " + amount },
	BadBalance:           "Anna päivä ja summa, esimerkiksi 1234,56.",

	CreditFromIs:    func(day string) string { return "Pankki- ja ePassi-maksut hyvitetään jäsenille " + day + " alkaen." },
	CreditFromUnset: "Pankkitietoja ei ole vielä tuotu, joten päivää, josta alkaen maksut hyvitetään jäsenille, ei ole valittu.",
	BusinessIDIs:    func(id string) string { return "Y-tunnus " + id },

	AllYears:       "Kaikki vuodet",
	AllCategories:  "Kaikki luokat",
	Counterparty:   "Maksaja / saaja",
	Member:         "Jäsen",
	InSuspense:     "kohdistamatta",
	NotCredited:    "ei hyvitetty",
	NoTransactions: "Ei tapahtumia.",

	SuspenseIntro:   "Maksut, joita ei voitu kohdistaa viitteellä. Kohdista maksu jäsenelle (ja halutessasi laskulle), tai merkitse se muuksi kuin jäsenen maksuksi. Nimen perusteella ehdotettu jäsen on vain ehdotus.",
	NoSuspense:      "Kaikki maksut on kohdistettu.",
	Suggested:       func(name string) string { return "Ehdotus nimen perusteella: " + name },
	AssignMember:    "Jäsen",
	AssignInvoice:   "Lasku (valinnainen)",
	Assign:          "Kohdista",
	NotAMember:      "Ei jäsenen maksu",
	NotAMemberHelp:  "Lahjoitus, myynti tai muu tulo: kirjataan muihin tuottoihin.",
	SuspenseProblem: func(err string) string { return "Kohdistus ei onnistunut: " + err },

	KindJournal:     "Holvin kirjanpitopäiväkirja (Raportit → Kirjanpitopäiväkirja, .xlsx)",
	KindEpassi:      "ePassin raportti palveluntarjoajalle (.xlsx, suomeksi tai ruotsiksi)",
	BankFiles:       "Pankki ja ePassi",
	BankTick:        "Tuo tämä tiedosto",
	CreditFromLabel: "Hyvitä jäsenille maksut alkaen",
	CreditFromHelp: func(suggested string) string {
		return "Rekisteritiedostot sisältävät jo maksut niiden viimeiseen päivitykseen asti. Valitse sitä seuraava päivä: aiemmat pankki- ja ePassi-rivit tallennetaan vain talousnäkymää varten, ja rekisterin tuonti torjuu tämän päivän jälkeiset maksut. Päivä valitaan kerran, eikä sitä voi myöhemmin muuttaa. Ehdotus " + suggested + " on rekisteristä tuotua viimeistä maksua seuraava päivä."
	},
	CreditFromSet: func(day string) string { return "Maksut hyvitetään jäsenille " + day + " alkaen (valittu aiemmin)." },
	Rows: func(total, fresh, known int) string {
		return fmt.Sprintf("%d tapahtumaa: %d uutta, %d jo tallennettu", total, fresh, known)
	},
	InOut: func(in, out string) string { return "Uusia tuloja " + in + " €, menoja " + out + " €" },
	Recategorised: func(n int) string {
		return fmt.Sprintf("Holvi on luokitellut %d %s uudelleen; Holvin luokka otetaan.", n, plural(n, "tapahtuman", "tapahtumaa"))
	},
	NewCategories:   func(names []string) string { return "Uudet luokat: " + strings.Join(names, ", ") },
	PaymentsHeading: "Kirjattavat maksut",
	Posting: func(p finance.Posting) string {
		switch p {
		case finance.ToMember:
			return "jäsenille viitteellä"
		case finance.ToInvoice:
			return "laskuille"
		case finance.ToSuspense:
			return "kohdistamattomiin"
		case finance.ToProvider:
			return "ePassin tilityksiä"
		case finance.AlreadyPosted:
			return "jo kirjattu"
		}
		return "ei kirjata"
	},
	EpassiTotals: func(n int, gross, net, fee string) string {
		return fmt.Sprintf("%d %s: brutto %s €, tilitetään %s €, palvelumaksut %s €", n, plural(n, "maksu", "maksua"), gross, net, fee)
	},
	Skipped:       func(n int) string { return fmt.Sprintf("%d otsikko- tai summariviä ohitettu.", n) },
	MissingRows:   "Tallennettu, mutta puuttuu tiedostosta:",
	Issue:         financeIssueFI,
	HolviProblem:  holviProblemFI,
	EpassiProblem: epassiProblemFI,
	RegistryPaidAfter: func(day string) string {
		return "Tiedostossa on maksuja " + day + " tai myöhemmin; ne hyvitetään pankkitiedoista."
	},
	JournalDone: func(added, recategorised, posted, suspense int) string {
		return fmt.Sprintf("%d uutta tapahtumaa, %d uudelleen luokiteltu, %d maksua kirjattu, joista %d kohdistamatta.", added, recategorised, posted, suspense)
	},
	EpassiDone: func(posted, suspense, already int) string {
		return fmt.Sprintf("%d maksua kirjattu, joista %d kohdistamatta; %d oli jo kirjattu.", posted, suspense, already)
	},

	BankPaymentWord:   "Pankkimaksu",
	EpassiPaymentWord: "ePassi-maksu",
	EpassiPayoutWord:  "ePassi-tilitys",
}

var enFinance = FinanceMessages{
	Finance:       "Finance",
	Report:        "Report",
	Transactions:  "Transactions",
	Suspense:      "Unmatched payments",
	NoData:        "No bank transactions imported yet. Import Holvi's accounting journal on the Import page.",
	BalanceOn:     func(day string) string { return "Balance " + day },
	Income:        "Income",
	Spending:      "Spending",
	Net:           "Net",
	Category:      "Category",
	Count:         "Count",
	Total:         "Total",
	Uncategorised: "Uncategorised",
	None:          "None.",
	Covers:        func(from, to string) string { return "Transactions " + from + " – " + to },

	RecordedBalances:     "Recorded balances",
	RecordedBalancesHelp: "Record the balance the bank gives at the end of a day (31.12., say). Every other balance comes from the nearest recorded one and the transactions in between, and each recorded balance is checked against the one before it.",
	NoRecordedBalances:   "No balances recorded yet.",
	Day:                  "Day",
	BalanceAmount:        "Balance (€)",
	Record:               "Record",
	Remove:               "Remove",
	Check:                "Check",
	Matches:              "matches",
	OffBy:                func(amount string) string { return "off by " + amount },
	BadBalance:           "Give a day and an amount like 1234.56.",

	CreditFromIs:    func(day string) string { return "Bank and Epassi payments credit members from " + day + "." },
	CreditFromUnset: "No bank data has been imported, so the day from which payments credit members has not been chosen.",
	BusinessIDIs:    func(id string) string { return "Business ID " + id },

	AllYears:       "All years",
	AllCategories:  "All categories",
	Counterparty:   "Payer / payee",
	Member:         "Member",
	InSuspense:     "unmatched",
	NotCredited:    "not credited",
	NoTransactions: "No transactions.",

	SuspenseIntro:   "Payments no reference matched. Match one to a member (and an invoice if you like), or mark it as not a member's payment. A member suggested by name is only a suggestion.",
	NoSuspense:      "Every payment is matched.",
	Suggested:       func(name string) string { return "Suggested by name: " + name },
	AssignMember:    "Member",
	AssignInvoice:   "Invoice (optional)",
	Assign:          "Match",
	NotAMember:      "Not a member's payment",
	NotAMemberHelp:  "A donation, a sale or other income: goes to other income.",
	SuspenseProblem: func(err string) string { return "Could not match it: " + err },

	KindJournal:     "Holvi's accounting journal (Reports → Accounting journal, .xlsx)",
	KindEpassi:      "Epassi's export for service providers (.xlsx, Finnish or Swedish)",
	BankFiles:       "Bank and Epassi",
	BankTick:        "Import this file",
	CreditFromLabel: "Credit members with payments from",
	CreditFromHelp: func(suggested string) string {
		return "The registry files already have payments up to when they were last updated. Choose the day after: earlier bank and Epassi rows are stored for the finance view only, and the registry import refuses payments from this day on. The day is chosen once and cannot be changed later. The suggestion, " + suggested + ", is the day after the last payment imported from the registry."
	},
	CreditFromSet: func(day string) string { return "Payments credit members from " + day + " (chosen before)." },
	Rows: func(total, fresh, known int) string {
		return fmt.Sprintf("%d transactions: %d new, %d already stored", total, fresh, known)
	},
	InOut: func(in, out string) string { return "New income " + in + " €, spending " + out + " €" },
	Recategorised: func(n int) string {
		return fmt.Sprintf("Holvi has recategorised %d %s; Holvi's category is taken.", n, plural(n, "transaction", "transactions"))
	},
	NewCategories:   func(names []string) string { return "New categories: " + strings.Join(names, ", ") },
	PaymentsHeading: "Payments to post",
	Posting: func(p finance.Posting) string {
		switch p {
		case finance.ToMember:
			return "to members by reference"
		case finance.ToInvoice:
			return "to invoices"
		case finance.ToSuspense:
			return "unmatched"
		case finance.ToProvider:
			return "Epassi payouts"
		case finance.AlreadyPosted:
			return "already posted"
		}
		return "not posted"
	},
	EpassiTotals: func(n int, gross, net, fee string) string {
		return fmt.Sprintf("%d %s: gross %s €, paid out %s €, commission %s €", n, plural(n, "payment", "payments"), gross, net, fee)
	},
	Skipped:       func(n int) string { return fmt.Sprintf("%d label or totals %s left out.", n, plural(n, "row", "rows")) },
	MissingRows:   "Stored, but missing from the file:",
	Issue:         financeIssueEN,
	HolviProblem:  holviProblemEN,
	EpassiProblem: epassiProblemEN,
	RegistryPaidAfter: func(day string) string {
		return "The file has payments on or after " + day + "; bank data credits those."
	},
	JournalDone: func(added, recategorised, posted, suspense int) string {
		return fmt.Sprintf("%d new transactions, %d recategorised, %d payments posted, %d of them unmatched.", added, recategorised, posted, suspense)
	},
	EpassiDone: func(posted, suspense, already int) string {
		return fmt.Sprintf("%d payments posted, %d of them unmatched; %d were posted before.", posted, suspense, already)
	},

	BankPaymentWord:   "Bank payment",
	EpassiPaymentWord: "Epassi payment",
	EpassiPayoutWord:  "Epassi payout",
}
