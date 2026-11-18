package i18n

import (
	"strconv"

	"github.com/HacklabJKL/kilta/internal/membership"
)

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

	// Member management
	FeeName:            "Jäsenmaksu",
	AddMember:          "Lisää jäsen",
	NewMember:          "Uusi jäsen",
	NewMemberHelp:      "Nimi riittää. Hakija ei ole vielä jäsen, eikä häntä laskuteta ennen kuin hän liittyy. Maksu alkaa oletuksena liittymistä seuraavan kuun alusta.",
	FirstNames:         "Etunimet",
	LastName:           "Sukunimi",
	Nick:               "Nimimerkki",
	Email:              "Sähköposti",
	Phone:              "Puhelin",
	LanguageLabel:      "Kieli",
	LabDefault:         "Yhdistyksen oletus",
	Municipality:       "Kotikunta",
	BirthYear:          "Syntymävuosi",
	Notes:              "Muistiinpanot",
	JoinedOn:           "Liittynyt",
	StatusLabel:        "Tila",
	MonthlyFee:         "Jäsenmaksu kuukaudessa",
	FeeStartsOn:        "Maksu alkaen",
	Save:               "Tallenna",
	Manage:             "Hallinta",
	EditDetails:        "Muokkaa tietoja",
	ChangeStatus:       "Muuta tilaa",
	StatusHelp:         "Jäsen-tila aloittaa jäsenyyden annettuna päivänä, muut tilat päättävät sen. Tyhjä päivä on tämä päivä. Päättymispäivälle osuva maksu veloitetaan vielä.",
	ChangeFee:          "Muuta maksua",
	FeeHelp:            "Jo veloitetut maksut pysyvät ennallaan. Uusi summa koskee ensimmäistä veloittamatonta kertaa alkaen annetusta päivästä.",
	FeeAmount:          "Summa kerralta",
	EffectiveFrom:      "Alkaen",
	WhichCharge:        "Mikä maksu",
	Note:               "Huomautus",
	RecordPayment:      "Kirjaa maksu",
	PaymentPlaceholder: "Käteinen, tilisiirto…",
	NoInvoice:          "Ei mikään lasku",
	Adjustment:         "Oikaisu",
	AdjustmentHelp:     "Positiivinen summa on jäsenen hyväksi (esim. alennus tai luottotappio), negatiivinen lisää velkaa. Vastatili on oletuksena jäsenmaksutuotot.",
	OtherAccount:       "Vastatili",
	ReverseEntry:       "Peru kirjaus",
	ReverseHelp:        "Kirjauksia ei muokata eikä poisteta: peruminen tekee vastakkaisen kirjauksen. Perutun kuukausimaksun kuukautta ei veloiteta uudelleen.",
	Entry:              "Kirjaus",
	Reason:             "Syy",
	History:            "Muutoshistoria",
	NoHistory:          "Ei vielä muutoksia.",
	When:               "Milloin",
	Who:                "Kuka",
	Action: func(a string) string {
		switch a {
		case "create":
			return "Lisätty"
		case "update":
			return "Tiedot"
		case "status":
			return "Tila"
		case "fee":
			return "Maksu"
		case "entry":
			return "Kirjaus"
		case "reverse":
			return "Peruminen"
		}
		return a
	},
	Every: func(n int64) string {
		switch n {
		case 1:
			return "kuukausittain"
		case 12:
			return "vuosittain"
		}
		return "joka " + strconv.FormatInt(n, 10) + ". kuukausi"
	},
	NotSaved:         func(reason string) string { return "Ei tallennettu: " + reason },
	ChangedMeanwhile: "Joku muu muutti jäsentä sillä välin. Mitään ei tallennettu: tarkista tiedot alta ja yritä uudelleen.",
	BadAmount:        func(in string) string { return "”" + in + "” ei ole summa euroina." },
	BadDate:          func(in string) string { return "”" + in + "” ei ole päivämäärä." },
	NotANumber:       func(in string) string { return "”" + in + "” ei kelpaa." },
	NameRequired:     "Anna etunimet, sukunimi tai molemmat.",
	PaymentPositive:  "Maksun on oltava positiivinen. Palautus kirjataan oikaisuna.",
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

	// Member management
	FeeName:            "Membership",
	AddMember:          "Add member",
	NewMember:          "New member",
	NewMemberHelp:      "A name is enough. An applicant is not a member yet and is not charged until they join. The fee starts on the 1st of the month after joining unless you say otherwise.",
	FirstNames:         "First names",
	LastName:           "Last name",
	Nick:               "Nick",
	Email:              "Email",
	Phone:              "Phone",
	LanguageLabel:      "Language",
	LabDefault:         "The lab's default",
	Municipality:       "Municipality",
	BirthYear:          "Birth year",
	Notes:              "Notes",
	JoinedOn:           "Joined on",
	StatusLabel:        "Status",
	MonthlyFee:         "Monthly fee",
	FeeStartsOn:        "Fee starts on",
	Save:               "Save",
	Manage:             "Manage",
	EditDetails:        "Edit details",
	ChangeStatus:       "Change status",
	StatusHelp:         "Becoming a member starts a membership on the day; the other statuses end it. An empty date is today. A charge falling on the last day is still charged.",
	ChangeFee:          "Change fee",
	FeeHelp:            "Charges already posted keep their amount. The new amount applies from the first period not yet charged on or after the day given.",
	FeeAmount:          "Amount each time",
	EffectiveFrom:      "From",
	WhichCharge:        "Which charge",
	Note:               "Note",
	RecordPayment:      "Record a payment",
	PaymentPlaceholder: "Cash, bank transfer…",
	NoInvoice:          "No particular invoice",
	Adjustment:         "Adjustment",
	AdjustmentHelp:     "A positive amount is in the member's favour (a discount, a write-off), a negative one adds to what they owe. The other side is membership fee income unless you pick another account.",
	OtherAccount:       "Other account",
	ReverseEntry:       "Reverse an entry",
	ReverseHelp:        "Entries are never edited or deleted: reversing posts an opposite entry. A reversed monthly charge is not charged again.",
	Entry:              "Entry",
	Reason:             "Reason",
	History:            "History",
	NoHistory:          "No changes yet.",
	When:               "When",
	Who:                "Who",
	Action: func(a string) string {
		switch a {
		case "create":
			return "Added"
		case "update":
			return "Details"
		case "status":
			return "Status"
		case "fee":
			return "Fee"
		case "entry":
			return "Entry"
		case "reverse":
			return "Reversal"
		}
		return a
	},
	Every: func(n int64) string {
		switch n {
		case 1:
			return "monthly"
		case 12:
			return "yearly"
		}
		return "every " + strconv.FormatInt(n, 10) + " months"
	},
	NotSaved:         func(reason string) string { return "Not saved: " + reason },
	ChangedMeanwhile: "Someone else changed this member in the meantime. Nothing was saved: check the details below and try again.",
	BadAmount:        func(in string) string { return "“" + in + "” is not an amount in euros." },
	BadDate:          func(in string) string { return "“" + in + "” is not a date." },
	NotANumber:       func(in string) string { return "“" + in + "” will not do." },
	NameRequired:     "Give first names, a last name, or both.",
	PaymentPositive:  "A payment must be positive. Record a refund as an adjustment.",
}
