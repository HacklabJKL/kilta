package i18n

// Finance: the bank account as a whole, and payments nobody has matched.
// Kept apart from Messages so these pages grow without touching everyone
// else's; TestEveryLanguageHasEveryFinanceMessage checks this catalog.

import (
	"context"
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

var fiFinance = FinanceMessages{
	Finance:       "Talous",
	Report:        "Raportti",
	Transactions:  "Tapahtumat",
	Suspense:      "Kohdistamattomat",
	NoData:        "Pankkitapahtumia ei ole vielä tuotu. Tuo pankin tiedostot Tuonti-sivulla.",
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

	CreditFromIs: func(day string) string {
		return "Pankin ja maksunvälittäjien maksut hyvitetään jäsenille " + day + " alkaen."
	},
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
}

var enFinance = FinanceMessages{
	Finance:       "Finance",
	Report:        "Report",
	Transactions:  "Transactions",
	Suspense:      "Unmatched payments",
	NoData:        "No bank transactions imported yet. Import the bank's files on the Import page.",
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

	CreditFromIs:    func(day string) string { return "Bank and payment provider payments credit members from " + day + "." },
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
}
