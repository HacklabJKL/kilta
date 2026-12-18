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
	Import        string // the navigation link and page title
	ImportIntro   string
	Files         string
	ImportButton  string
	Reads         func(formats []string) string
	TooMuch       func(max int) string
	Attention     string
	Unmatched     func(n int, amount string) string
	MatchThem     string
	NotImported   func(name string) string
	Reason        func(importer.Reason) string
	Issue         func(finance.Issue) string
	Problem       func(bank.Problem) string
	MissingFrom   func(name string, n int) string
	Imported      func(n int) string
	NothingNew    string
	Added         func(n int) string
	Posted        func(p finance.Posting, n int) string
	Recategorised func(n int) string
	Paired        func(n int) string
	FileFacts     func(p finance.Plan) string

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
	case finance.OtherAccount:
		return "Tiedosto on toiselta tililtä. Tämän labin tili on " + i.Text + "."
	case finance.CreditFromTooEarly:
		return "Päivän on oltava alkusaldojen ja aiempien kirjausten (" + dmy(string(i.Date)) + ") jälkeen."
	case finance.FileProblems:
		return fmt.Sprintf("Tiedostossa on %d virhettä.", i.N)
	case finance.Missing:
		return fmt.Sprintf("%d jo tallennettua tapahtumaa tältä ajalta puuttuu tiedostosta.", i.N)
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s ennen %s tallennettiin, mutta niitä ei hyvitetty jäsenille: alkusaldot ja aiemmat kirjaukset sisältävät ne jo.", i.N, plural(i.N, "maksu", "maksua"), dmy(string(i.Date)))
	}
	return string(i.Code)
}

func bankIssueEN(i finance.Issue) string {
	switch i.Code {
	case finance.OtherBusiness:
		return "This file is from another Business ID's account. This lab's is " + i.Text + "."
	case finance.OtherAccount:
		return "This file is from another account. This lab's is " + i.Text + "."
	case finance.CreditFromTooEarly:
		return "The day must come after the opening balances and past entries (" + dmy(string(i.Date)) + ")."
	case finance.FileProblems:
		return fmt.Sprintf("The file has %d %s.", i.N, plural(i.N, "problem", "problems"))
	case finance.Missing:
		return fmt.Sprintf("%d %s already stored for this period %s missing from the file.", i.N, plural(i.N, "transaction", "transactions"), plural(i.N, "is", "are"))
	case finance.BeforeCreditFrom:
		return fmt.Sprintf("%d %s before %s %s stored but not credited to members: the opening balances and past entries already count %s.", i.N, plural(i.N, "payment", "payments"), dmy(string(i.Date)), plural(i.N, "was", "were"), plural(i.N, "it", "them"))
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
	case holvi.NoIBAN:
		return "IBAN puuttuu."
	case holvi.NoFilingID:
		return fmt.Sprintf("Rivi %d: ei arkistointitunnusta (Filing ID).", p.Row)
	case holvi.SameIDTwice:
		return fmt.Sprintf("Rivi %d: sama arkistointitunnus kahdesti: %s", p.Row, p.Text)
	case holvi.OtherMoney:
		return fmt.Sprintf("Rivi %d: valuutta ei ole euro: %s", p.Row, p.Text)
	case holvi.TotalsDiffer:
		return "Rivien summat eivät täsmää tiedoston alussa oleviin yhteissummiin (" + p.Text + "). Lataa tiedosto uudelleen."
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
	case holvi.NoIBAN:
		return "No IBAN."
	case holvi.NoFilingID:
		return fmt.Sprintf("Row %d: no filing ID.", p.Row)
	case holvi.SameIDTwice:
		return fmt.Sprintf("Row %d: the same filing ID twice: %s", p.Row, p.Text)
	case holvi.OtherMoney:
		return fmt.Sprintf("Row %d: the currency is not euro: %s", p.Row, p.Text)
	case holvi.TotalsDiffer:
		return "The rows do not add up to the totals at the top of the file (" + p.Text + "). Download it again."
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

// fileFacts is a file's format, by its short name, and what it covers: the
// period, as the file says or else as its rows span, or the number of
// payments.
func fileFacts(p finance.Plan, names map[string]string, payments func(n int) string) string {
	out := names[p.Format]
	if out == "" {
		out = p.Format
	}
	from, to := p.Statement.From, p.Statement.To
	if from == "" {
		for _, t := range p.Statement.Transactions {
			if from == "" || t.BookedOn < from {
				from = t.BookedOn
			}
			if t.BookedOn > to {
				to = t.BookedOn
			}
		}
	}
	switch {
	case p.Provider != nil:
		out += " · " + payments(len(p.Provider.Payments))
	case from != "":
		out += " · " + dmy(string(from)) + "–" + dmy(string(to))
	}
	return out
}

var fiBank = BankMessages{
	Import:       "Tuonti",
	ImportIntro:  "Valitse pankin tai maksunvälittäjän tiedostot ja tuo ne. Tapahtumat tallennetaan talousnäkymää varten, ja maksut hyvitetään jäsenille ja laskuille viitteen perusteella. Saman tiedoston voi tuoda uudelleen: mitään ei kirjata kahdesti.",
	Files:        "Tiedostot",
	ImportButton: "Tuo",
	Reads: func(formats []string) string {
		var names []string
		for _, id := range formats {
			switch id {
			case holvi.Format:
				names = append(names, "Holvin kirjanpitopäiväkirja (Raportit → Kirjanpitopäiväkirja)")
			case holvi.StatementFormat:
				names = append(names, "Holvin tiliote")
			case epassi.Format:
				names = append(names, "ePassin raportti palveluntarjoajalle")
			default:
				names = append(names, id)
			}
		}
		return "Kilta lukee: " + strings.Join(names, ", ") + "."
	},
	TooMuch:   func(max int) string { return fmt.Sprintf("Valitse 1–%d tiedostoa.", max) },
	Attention: "Vaatii huomiota",
	Unmatched: func(n int, amount string) string {
		return fmt.Sprintf("%d %s (%s €) ilman tunnettua viitettä.", n, plural(n, "maksu", "maksua"), amount)
	},
	MatchThem:   "Kohdista ne",
	NotImported: func(name string) string { return name + " jäi tuomatta:" },
	Reason: func(r importer.Reason) string {
		switch r {
		case importer.TooLarge:
			return "Tiedosto on liian suuri."
		case importer.NotText:
			return "Kilta ei lue tätä tiedostomuotoa."
		case importer.Empty:
			return "Tiedosto on tyhjä."
		}
		return "Tiedostoa ei tunnistettu."
	},
	Issue:   bankIssueFI,
	Problem: bankProblemFI,
	MissingFrom: func(name string, n int) string {
		return fmt.Sprintf("%s: %d jo tallennettua %s tältä ajalta puuttuu tiedostosta. Tarkista ne pankista.", name, n, plural(n, "tapahtuma", "tapahtumaa"))
	},
	Imported: func(n int) string {
		if n == 1 {
			return "Tiedosto tuotu"
		}
		return fmt.Sprintf("%d tiedostoa tuotu", n)
	},
	NothingNew: "Ei mitään uutta: kaikki oli jo tuotu.",
	Added: func(n int) string {
		return fmt.Sprintf("%d %s tallennettu", n, plural(n, "uusi tapahtuma", "uutta tapahtumaa"))
	},
	Posted: func(p finance.Posting, n int) string {
		switch p {
		case finance.ToMember:
			return fmt.Sprintf("%d %s hyvitetty jäsenille", n, plural(n, "maksu", "maksua"))
		case finance.ToInvoice:
			return fmt.Sprintf("%d %s maksettu", n, plural(n, "lasku", "laskua"))
		case finance.ToProvider:
			return fmt.Sprintf("%d %s", n, plural(n, "maksunvälittäjän tilitys", "maksunvälittäjien tilitystä"))
		}
		return fmt.Sprintf("%d %s", n, p)
	},
	Recategorised: func(n int) string {
		return fmt.Sprintf("Pankki on luokitellut %d %s uudelleen; luokat päivitetty.", n, plural(n, "tapahtuman", "tapahtumaa"))
	},
	Paired: func(n int) string {
		return fmt.Sprintf("%d %s jo tallennettu pankin toisesta tiedostosta; tiedot yhdistetty", n, plural(n, "tapahtuma oli", "tapahtumaa oli"))
	},
	FileFacts: func(p finance.Plan) string {
		names := map[string]string{holvi.Format: "Holvin kirjanpitopäiväkirja", holvi.StatementFormat: "Holvin tiliote", epassi.Format: epassi.Name}
		return fileFacts(p, names, func(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "maksu", "maksua")) })
	},

	BankPaymentWord:     "Pankkimaksu",
	ProviderPaymentWord: func(name string) string { return name + "-maksu" },
	ProviderPayoutWord:  func(source string) string { return providerName(source) + "-tilitys" },
}

var enBank = BankMessages{
	Import:       "Import",
	ImportIntro:  "Choose the files from the bank or a payment provider and import them. Transactions are stored for the finance view, and payments credit members and invoices by their reference. The same file can be imported again: nothing is posted twice.",
	Files:        "Files",
	ImportButton: "Import",
	Reads: func(formats []string) string {
		var names []string
		for _, id := range formats {
			switch id {
			case holvi.Format:
				names = append(names, "Holvi's accounting journal (Reports → Accounting journal)")
			case holvi.StatementFormat:
				names = append(names, "Holvi's account statement")
			case epassi.Format:
				names = append(names, "Epassi's export for service providers")
			default:
				names = append(names, id)
			}
		}
		if n := len(names); n > 1 {
			return "Kilta reads " + strings.Join(names[:n-1], ", ") + " and " + names[n-1] + "."
		}
		return "Kilta reads " + strings.Join(names, "") + "."
	},
	TooMuch:   func(max int) string { return fmt.Sprintf("Choose 1 to %d files.", max) },
	Attention: "Needs attention",
	Unmatched: func(n int, amount string) string {
		return fmt.Sprintf("%d %s (%s €) without a reference Kilta knows.", n, plural(n, "payment", "payments"), amount)
	},
	MatchThem:   "Match them",
	NotImported: func(name string) string { return name + " was not imported:" },
	Reason: func(r importer.Reason) string {
		switch r {
		case importer.TooLarge:
			return "The file is too large."
		case importer.NotText:
			return "Kilta does not read this kind of file."
		case importer.Empty:
			return "The file is empty."
		}
		return "Kilta does not recognise the file."
	},
	Issue:   bankIssueEN,
	Problem: bankProblemEN,
	MissingFrom: func(name string, n int) string {
		return fmt.Sprintf("%s: %d %s already stored for this period %s missing from the file. Check %s at the bank.",
			name, n, plural(n, "transaction", "transactions"), plural(n, "is", "are"), plural(n, "it", "them"))
	},
	Imported: func(n int) string {
		if n == 1 {
			return "File imported"
		}
		return fmt.Sprintf("%d files imported", n)
	},
	NothingNew: "Nothing new: everything was already imported.",
	Added: func(n int) string {
		return fmt.Sprintf("%d new %s stored", n, plural(n, "transaction", "transactions"))
	},
	Posted: func(p finance.Posting, n int) string {
		switch p {
		case finance.ToMember:
			return fmt.Sprintf("%d %s credited to members", n, plural(n, "payment", "payments"))
		case finance.ToInvoice:
			return fmt.Sprintf("%d %s paid", n, plural(n, "invoice", "invoices"))
		case finance.ToProvider:
			return fmt.Sprintf("%d %s from payment providers", n, plural(n, "payout", "payouts"))
		}
		return fmt.Sprintf("%d %s", n, p)
	},
	Recategorised: func(n int) string {
		return fmt.Sprintf("The bank has recategorised %d %s; the categories are updated.", n, plural(n, "transaction", "transactions"))
	},
	Paired: func(n int) string {
		return fmt.Sprintf("%d %s already stored from the bank's other file; the two are combined", n, plural(n, "transaction was", "transactions were"))
	},
	FileFacts: func(p finance.Plan) string {
		names := map[string]string{holvi.Format: "Holvi journal", holvi.StatementFormat: "Holvi statement", epassi.Format: epassi.Name}
		return fileFacts(p, names, func(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "payment", "payments")) })
	},

	BankPaymentWord:     "Bank payment",
	ProviderPaymentWord: func(name string) string { return name + " payment" },
	ProviderPayoutWord:  func(source string) string { return providerName(source) + " payout" },
}
