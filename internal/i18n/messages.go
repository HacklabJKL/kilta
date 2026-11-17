package i18n

import "github.com/HacklabJKL/kilta/internal/membership"

var fi = Messages{
	LanguageName: "Suomi",

	Members: "Jäsenet",
	MyPage:  "Oma sivu",
	SignIn:  "Kirjaudu sisään",
	SignOut: "Kirjaudu ulos",
	APIDocs: "API",

	NotLinkedTitle: "Tunnustasi ei ole vielä yhdistetty jäseneen",
	NotLinkedBody:  "Kirjautuminen onnistui, mutta tunnusta ei ole vielä yhdistetty jäsentietoihisi. Pyydä hallitusta yhdistämään se. He tarvitsevat tämän tunnisteen:",
	YourID:         "Tunnisteesi",
	RolesAtSignIn:  "Roolit, jotka tunnistautumispalvelu kertoi kirjautuessasi:",
	NoRoles:        "ei yhtään",
	ExpiredTitle:   "Kirjautumislinkki on vanhentunut",
	ExpiredBody:    "Tätä kirjautumislinkkiä on jo käytetty tai se on vanhentunut. Sivun lataaminen uudelleen ei auta.",
	SignInAgain:    "Kirjaudu uudelleen",
	SignedOutTitle: "Olet kirjautunut ulos",
	SignedOutBody:  "Kirjauduit ulos sekä täältä että tunnistautumispalvelusta.",
	FailedTitle:    "Kirjautuminen ei onnistunut",
	FailedBody:     "Kirjautuminen epäonnistui. Yritä hetken päästä uudelleen. Jos ongelma jatkuu, kerro siitä hallitukselle.",
	NotSetUpTitle:  "Kirjautuminen ei ole vielä käytössä",
	NotSetUpBody:   "Kirjautumista ei ole vielä otettu käyttöön tässä palvelussa. Ylläpito ottaa sen käyttöön.",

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
	MyPage:  "My page",
	SignIn:  "Sign in",
	SignOut: "Sign out",
	APIDocs: "API",

	NotLinkedTitle: "Your account is not linked to a member yet",
	NotLinkedBody:  "You are signed in, but your account is not linked to your membership yet. Ask the board to link it. They will need this ID:",
	YourID:         "Your ID",
	RolesAtSignIn:  "Roles your sign-in provider gave when you signed in:",
	NoRoles:        "none",
	ExpiredTitle:   "This sign-in link has expired",
	ExpiredBody:    "This sign-in link has already been used or is too old. Reloading the page will not help.",
	SignInAgain:    "Sign in again",
	SignedOutTitle: "You are signed out",
	SignedOutBody:  "You are signed out here and at your sign-in provider.",
	FailedTitle:    "Sign-in did not work",
	FailedBody:     "Signing in failed. Try again in a moment. If it keeps happening, tell the board.",
	NotSetUpTitle:  "Sign-in is not available yet",
	NotSetUpBody:   "Sign-in has not been set up for this site yet. Whoever runs it will set it up.",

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
