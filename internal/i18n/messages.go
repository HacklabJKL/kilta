package i18n

import "github.com/HacklabJKL/kilta/internal/membership"

var fi = Messages{
	LanguageName: "Suomi",

	Members: "Jäsenet",
	SignOut: "Kirjaudu ulos",
	APIDocs: "API",

	FeesPerMonth: "Maksut kuukaudessa",
	InDebt:       "Velkaa",
	Outstanding:  "Saatavat",
	NoMembers:    "Ei vielä jäseniä.",
	Name:         "Nimi",
	Reference:    "Viite",
	Fee:          "Maksu",
	Balance:      "Saldo",
	MonthsOwed:   "Kuukautta rästissä",
	ChargedTo:    "Laskutettu asti",

	AllMembers:      "Kaikki jäsenet",
	Joined:          func(on string) string { return "liittynyt " + on },
	OldReference:    func(ref string) string { return "vanha viite " + ref },
	ChargedTotal:    "Laskutettu yhteensä",
	PaidTotal:       "Maksettu yhteensä",
	Ledger:          "Tilitapahtumat",
	NoLedgerEntries: "Ei vielä tapahtumia.",
	Date:            "Päivä",
	Kind:            "Laji",
	Description:     "Selite",
	Amount:          "Summa",
	EntryKind: func(kind string) string {
		switch kind {
		case "debit":
			return "Veloitus"
		case "credit":
			return "Hyvitys"
		}
		return kind
	},
	Invoices:    "Laskut",
	Invoice:     "Lasku",
	Due:         "Eräpäivä",
	Open:        "Avoinna",
	InvoicePaid: "Maksettu",
	Status: func(s membership.Status) string {
		switch s {
		case membership.Active:
			return "Jäsen"
		case membership.Paused:
			return "Tauolla"
		case membership.Unpaid:
			return "Maksamatta"
		case membership.Former:
			return "Entinen jäsen"
		case membership.Applicant:
			return "Hakija"
		}
		return string(s)
	},

	Months: [12]string{"tammikuu", "helmikuu", "maaliskuu", "huhtikuu", "toukokuu", "kesäkuu",
		"heinäkuu", "elokuu", "syyskuu", "lokakuu", "marraskuu", "joulukuu"},
}

var en = Messages{
	LanguageName: "English",

	Members: "Members",
	SignOut: "Sign out",
	APIDocs: "API",

	FeesPerMonth: "Fees per month",
	InDebt:       "In debt",
	Outstanding:  "Outstanding",
	NoMembers:    "No members yet.",
	Name:         "Name",
	Reference:    "Reference",
	Fee:          "Fee",
	Balance:      "Balance",
	MonthsOwed:   "Months owed",
	ChargedTo:    "Charged to",

	AllMembers:      "All members",
	Joined:          func(on string) string { return "joined " + on },
	OldReference:    func(ref string) string { return "old reference " + ref },
	ChargedTotal:    "Charged in total",
	PaidTotal:       "Paid in total",
	Ledger:          "Ledger",
	NoLedgerEntries: "No ledger entries yet.",
	Date:            "Date",
	Kind:            "Kind",
	Description:     "Description",
	Amount:          "Amount",
	EntryKind: func(kind string) string {
		switch kind {
		case "debit":
			return "Charge"
		case "credit":
			return "Credit"
		}
		return kind
	},
	Invoices:    "Invoices",
	Invoice:     "Invoice",
	Due:         "Due",
	Open:        "Open",
	InvoicePaid: "Paid",
	Status: func(s membership.Status) string {
		switch s {
		case membership.Active:
			return "Member"
		case membership.Paused:
			return "Paused"
		case membership.Unpaid:
			return "Unpaid"
		case membership.Former:
			return "Former member"
		case membership.Applicant:
			return "Applicant"
		}
		return string(s)
	},

	Months: [12]string{"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"},
}
