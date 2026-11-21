package i18n

// Bank statements: the Import page and what an import writes into the
// books. Kept apart from Messages so these pages grow without touching
// everyone else's; TestEveryLanguageHasEveryBankMessage checks this catalog.

import (
	"context"
	"fmt"
	"strings"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
)

// BankMessages is the text of the Import page.
type BankMessages struct {
	Import          string // the navigation link and page title
	ImportIntro     string
	FormatsHeading  string
	FormatName      func(id string) string
	Files           string
	ReviewButton    string
	CreditFromLabel string
	CreditFromHelp  func(suggested string) string
	CreditFromSet   func(day string) string
	ReviewTitle     string
	ReviewIntro     string
	Tick            string
	ImportButton    string
	StartOver       string
	NotRecognised   string
	Reason          func(importer.Reason) string
	BusinessIDIs    func(id string) string
	Rows            func(total, fresh, known int) string
	InOut           func(in, out string) string
	Recategorised   func(n int) string
	NewCategories   func(names []string) string
	PaymentsHeading string
	Posting         func(finance.Posting) string
	ProviderTotals  func(n int, gross, fee string) string
	Skipped         func(n int) string
	MissingRows     string
	Issue           func(finance.Issue) string
	Problem         func(bank.Problem) string
	ResultsTitle    string
	Done            func(o finance.Outcome) string
	NothingTicked   string

	// What an import writes into the lab's books, in the lab's language.
	BankPaymentWord     string
	ProviderPaymentWord func(name string) string
	ProviderPayoutWord  func(source string) string
}

// BankWords are a language's words for what an import writes into the
// lab's books.
func BankWords(language string) finance.Words {
	b := BankFor(Lang(language))
	return finance.Words{
		BankPayment: b.BankPaymentWord, ProviderPayment: b.ProviderPaymentWord, ProviderPayout: b.ProviderPayoutWord,
		Language: language,
	}
}

// providerName is a provider's name by its source.
func providerName(source string) string {
	switch source {
	case epassi.Source:
		return epassi.Name
	}
	return source
}

var bankCatalog = map[Lang]*BankMessages{Finnish: &fiBank, English: &enBank}

// B is the bank messages for the request's language.
func B(ctx context.Context) *BankMessages { return BankFor(FromContext(ctx)) }

// BankFor returns the bank messages in a language, Finnish if it is not one
// we have.
func BankFor(l Lang) *BankMessages {
	if m, ok := bankCatalog[l]; ok {
		return m
	}
	return &fiBank
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// dmy writes an ISO day the Finnish way, which both languages' pages use in
// running text: 31.12.2025.
func dmy(iso string) string {
	y, rest, ok := strings.Cut(iso, "-")
	m, d, ok2 := strings.Cut(rest, "-")
	if !ok || !ok2 {
		return iso
	}
	return strings.TrimLeft(d, "0") + "." + strings.TrimLeft(m, "0") + "." + y
}

func bankIssueFI(i finance.Issue) string {
	switch i.Code {
	case finance.OtherBusiness:
		return "Tiedosto on toisen Y-tunnuksen tililtä. Tämän labin tunnus on " + i.Text + "."
	case finance.NoCreditFrom:
		return "Valitse ensin päivä, josta alkaen maksut hyvitetään jäsenille."
	case finance.CreditFromTooEarly:
		return "Päivän on oltava vanhasta rekisteristä tuotujen saldojen (" + dmy(string(i.Date)) + ") jälkeen."
	case finance.FileProblems:
		return fmt.Sprintf("Tiedostossa on %d virhettä.", i.N)
	case finance.Missing:
		return fmt.Sprintf("%d jo tallennettua tapahtumaa tältä ajalta puuttuu tiedostosta.", i.N)
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s ennen %s tallennetaan vain, eikä niitä hyvitetä jäsenille.", i.N, plural(i.N, "maksu", "maksua"), dmy(string(i.Date)))
	}
	return string(i.Code)
}

func bankIssueEN(i finance.Issue) string {
	switch i.Code {
	case finance.OtherBusiness:
		return "This file is from another Business ID's account. This lab's is " + i.Text + "."
	case finance.NoCreditFrom:
		return "First choose the day from which payments credit members."
	case finance.CreditFromTooEarly:
		return "The day must come after the balances brought over from the old register (" + dmy(string(i.Date)) + ")."
	case finance.FileProblems:
		return fmt.Sprintf("The file has %d %s.", i.N, plural(i.N, "problem", "problems"))
	case finance.Missing:
		return fmt.Sprintf("%d %s already stored for this period %s missing from the file.", i.N, plural(i.N, "transaction", "transactions"), plural(i.N, "is", "are"))
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s before %s %s only stored, not credited to members.", i.N, plural(i.N, "payment", "payments"), dmy(string(i.Date)), plural(i.N, "is", "are"))
	}
	return string(i.Code)
}

func bankProblemFI(p bank.Problem) string {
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
	case epassi.NoID:
		return fmt.Sprintf("Rivi %d: ei veloituksen tunnusta.", p.Row)
	case epassi.BadAmount:
		return fmt.Sprintf("Rivi %d: summaa ei voi lukea: %s", p.Row, p.Text)
	case epassi.NotPositive:
		return fmt.Sprintf("Rivi %d: summa ei ole positiivinen: %s", p.Row, p.Text)
	case epassi.SameIDTwice:
		return fmt.Sprintf("Rivi %d: sama veloituksen tunnus kahdesti: %s", p.Row, p.Text)
	}
	return fmt.Sprintf("Rivi %d: %s %s", p.Row, p.Code, p.Text)
}

func bankProblemEN(p bank.Problem) string {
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
	case epassi.NoID:
		return fmt.Sprintf("Row %d: no payment id.", p.Row)
	case epassi.BadAmount:
		return fmt.Sprintf("Row %d: the amount cannot be read: %s", p.Row, p.Text)
	case epassi.NotPositive:
		return fmt.Sprintf("Row %d: the amount is not positive: %s", p.Row, p.Text)
	case epassi.SameIDTwice:
		return fmt.Sprintf("Row %d: the same payment id twice: %s", p.Row, p.Text)
	}
	return fmt.Sprintf("Row %d: %s %s", p.Row, p.Code, p.Text)
}

var fiBank = BankMessages{
	Import:         "Tuonti",
	ImportIntro:    "Tuo pankin tiedostot: tapahtumat tallennetaan talousnäkymää varten, ja maksut hyvitetään jäsenille ja laskuille viitteen perusteella. Saman tiedoston tai päällekkäisen ajanjakson voi tuoda uudelleen: mitään ei tallenneta tai kirjata kahdesti.",
	FormatsHeading: "Tunnetut tiedostot",
	FormatName: func(id string) string {
		switch id {
		case holvi.Format:
			return "Holvin kirjanpitopäiväkirja (Raportit → Kirjanpitopäiväkirja, .xlsx)"
		case epassi.Format:
			return "ePassin raportti palveluntarjoajalle (.xlsx, suomeksi tai ruotsiksi)"
		}
		return id
	},
	Files:           "Tiedostot",
	ReviewButton:    "Tarkista",
	CreditFromLabel: "Hyvitä jäsenille maksut alkaen",
	CreditFromHelp: func(suggested string) string {
		return "Aiemmat rivit tallennetaan vain talousnäkymää varten. Jos jäsenet tuotiin vanhasta rekisteristä, valitse tuontia seuraava päivä: tuodut saldot sisältävät jo maksut siihen asti. Päivä valitaan kerran, eikä sitä voi myöhemmin muuttaa. Ehdotus: " + suggested + "."
	},
	CreditFromSet: func(day string) string { return "Maksut hyvitetään jäsenille " + day + " alkaen." },
	ReviewTitle:   "Tarkista tuonti",
	ReviewIntro:   "Mitään ei ole vielä tallennettu. Valitse tuotavat tiedostot.",
	Tick:          "Tuo tämä tiedosto",
	ImportButton:  "Tuo valitut",
	StartOver:     "Aloita alusta",
	NotRecognised: "Tunnistamattomat tiedostot",
	Reason: func(r importer.Reason) string {
		switch r {
		case importer.TooLarge:
			return "liian suuri"
		case importer.NotText:
			return "ei tunnettu tiedostomuoto"
		case importer.Empty:
			return "tyhjä"
		}
		return "ei tunnistettu"
	},
	BusinessIDIs: func(id string) string { return "Y-tunnus " + id },
	Rows: func(total, fresh, known int) string {
		return fmt.Sprintf("%d tapahtumaa: %d uutta, %d jo tallennettu", total, fresh, known)
	},
	InOut: func(in, out string) string { return "Uusia tuloja " + in + " €, menoja " + out + " €" },
	Recategorised: func(n int) string {
		return fmt.Sprintf("Pankki on luokitellut %d %s uudelleen; pankin luokka otetaan.", n, plural(n, "tapahtuman", "tapahtumaa"))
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
			return "maksunvälittäjien tilityksiä"
		case finance.AlreadyPosted:
			return "jo kirjattu"
		}
		return string(p)
	},
	ProviderTotals: func(n int, gross, fee string) string {
		return fmt.Sprintf("%d %s: brutto %s €, palvelumaksut %s €", n, plural(n, "maksu", "maksua"), gross, fee)
	},
	Skipped:      func(n int) string { return fmt.Sprintf("%d otsikko- tai summariviä ohitettu.", n) },
	MissingRows:  "Tallennettu, mutta puuttuu tiedostosta:",
	Issue:        bankIssueFI,
	Problem:      bankProblemFI,
	ResultsTitle: "Tuonnin tulos",
	Done: func(o finance.Outcome) string {
		return fmt.Sprintf("%d uutta tapahtumaa, %d uudelleen luokiteltu, %d maksua kirjattu, joista %d kohdistamatta.",
			o.Added, o.Recategorised, o.Payments.Posted(), o.Payments[finance.ToSuspense].N)
	},
	NothingTicked: "Yhtään tiedostoa ei valittu.",

	BankPaymentWord:     "Pankkimaksu",
	ProviderPaymentWord: func(name string) string { return name + "-maksu" },
	ProviderPayoutWord:  func(source string) string { return providerName(source) + "-tilitys" },
}

var enBank = BankMessages{
	Import:         "Import",
	ImportIntro:    "Import the bank's files: transactions are stored for the finance view, and payments credit members and invoices by their reference. The same file, or an overlapping period, can be imported again: nothing is stored or posted twice.",
	FormatsHeading: "Files Kilta reads",
	FormatName: func(id string) string {
		switch id {
		case holvi.Format:
			return "Holvi's accounting journal (Reports → Accounting journal, .xlsx)"
		case epassi.Format:
			return "Epassi's export for service providers (.xlsx, Finnish or Swedish)"
		}
		return id
	},
	Files:           "Files",
	ReviewButton:    "Review",
	CreditFromLabel: "Credit members with payments from",
	CreditFromHelp: func(suggested string) string {
		return "Earlier rows are stored for the finance view only. If members were brought over from the old register, choose the day after: their balances already count payments up to then. The day is chosen once and cannot be changed later. Suggested: " + suggested + "."
	},
	CreditFromSet: func(day string) string { return "Payments credit members from " + day + "." },
	ReviewTitle:   "Review the import",
	ReviewIntro:   "Nothing has been stored yet. Choose the files to import.",
	Tick:          "Import this file",
	ImportButton:  "Import the chosen files",
	StartOver:     "Start over",
	NotRecognised: "Files not recognised",
	Reason: func(r importer.Reason) string {
		switch r {
		case importer.TooLarge:
			return "too large"
		case importer.NotText:
			return "not a format Kilta reads"
		case importer.Empty:
			return "empty"
		}
		return "not recognised"
	},
	BusinessIDIs: func(id string) string { return "Business ID " + id },
	Rows: func(total, fresh, known int) string {
		return fmt.Sprintf("%d transactions: %d new, %d already stored", total, fresh, known)
	},
	InOut: func(in, out string) string { return "New income " + in + " €, spending " + out + " €" },
	Recategorised: func(n int) string {
		return fmt.Sprintf("The bank has recategorised %d %s; the bank's category is taken.", n, plural(n, "transaction", "transactions"))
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
			return "payouts from payment providers"
		case finance.AlreadyPosted:
			return "already posted"
		}
		return string(p)
	},
	ProviderTotals: func(n int, gross, fee string) string {
		return fmt.Sprintf("%d %s: gross %s €, commission %s €", n, plural(n, "payment", "payments"), gross, fee)
	},
	Skipped:      func(n int) string { return fmt.Sprintf("%d label or totals %s left out.", n, plural(n, "row", "rows")) },
	MissingRows:  "Stored, but missing from the file:",
	Issue:        bankIssueEN,
	Problem:      bankProblemEN,
	ResultsTitle: "Import results",
	Done: func(o finance.Outcome) string {
		return fmt.Sprintf("%d new transactions, %d recategorised, %d payments posted, %d of them unmatched.",
			o.Added, o.Recategorised, o.Payments.Posted(), o.Payments[finance.ToSuspense].N)
	},
	NothingTicked: "No file was chosen.",

	BankPaymentWord:     "Bank payment",
	ProviderPaymentWord: func(name string) string { return name + " payment" },
	ProviderPayoutWord:  func(source string) string { return providerName(source) + " payout" },
}
