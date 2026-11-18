package i18n

import (
	"fmt"

	"github.com/HacklabJKL/kilta/internal/importer/registry"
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

	// Import
	Import:            "Tuonti",
	ImportIntro:       "Pudota tiedostot tähän, yksi tai satoja kerralla. Kunkin tiedoston laji päätellään sen sisällöstä, ei nimestä. Mitään ei tallenneta ennen kuin olet tarkistanut tiedostot.",
	ImportFiles:       "Tiedostot",
	ImportStatusFor:   "Jäsentiedostojen tila",
	ImportStatusHelp:  "Vanha rekisteri piti tilan hakemistona, joten tiedostot eivät kerro sitä. Tilan voi vaihtaa jäsenkohtaisesti tarkistuksessa.",
	ImportReviewFiles: "Tarkista tiedostot",
	ImportAccepted:    "Tuotavat tiedostot",
	ImportKind:        importKindFI,
	ImportBankNote:    "Rekisterin maksuilla ei ole pankin tunnistetta. Siksi pankki- ja ePassi-maksut hyvitetään jäsenille vasta ensimmäisellä pankkituonnilla valittavasta päivästä alkaen, joka on rekisterin viimeisen maksun jälkeen, ja rekisterin tuonti torjuu siitä alkaen tehdyt maksut. Samaa maksua ei hyvitetä kahdesti.",
	ImportNoFiles:     "Tiedostoja ei tullut perille.",
	ImportTooMany:     func(n int) string { return fmt.Sprintf("Enintään %d tiedostoa kerralla.", n) },
	ImportReviewTitle: func(n int) string {
		if n == 1 {
			return "Tarkista 1 tiedosto"
		}
		return fmt.Sprintf("Tarkista %d tiedostoa", n)
	},
	ImportNotRecognised: "Tunnistamattomat",
	ImportReason:        importReasonFI,
	ImportReady:         "valmis",
	ImportToCheck:       "tarkista",
	ImportBlocked:       "ei voi tuoda",
	ImportAlready:       "jo tuotu",
	ImportTick:          "Tuo tämä jäsen",
	ImportDetails:       "Tiedot",
	ImportStatus:        "Tila",
	ImportFirstNames:    "Etunimet",
	ImportLastName:      "Sukunimi",
	ImportEndMonth:      "Päättyi",
	ImportFile:          "Tiedosto",
	ImportFeeNow:        "Maksu tästä eteenpäin",
	ImportFeeFrom:       func(fee, month string) string { return fee + " " + month + " alkaen" },
	ImportEmail:         "Sähköposti",
	ImportLanguageTown:  "Kieli · kunta",
	ImportLedgerCounts: func(c, p, a int) string {
		s := fmt.Sprintf("%d %s, %d %s", c, plural(c, "veloitus", "veloitusta"), p, plural(p, "maksu", "maksua"))
		if a > 0 {
			s += fmt.Sprintf(", %d %s", a, plural(a, "oikaisu", "oikaisua"))
		}
		return s
	},
	ImportDoorKeys: "Oven avaimet",
	ImportEntries:  func(n int) string { return fmt.Sprintf("Kaikki %d tapahtumaa", n) },
	ImportEntryKind: func(k registry.EntryKind) string {
		switch k {
		case registry.Charge:
			return "veloitus"
		case registry.Payment:
			return "maksu"
		case registry.Adjustment:
			return "oikaisu"
		}
		return string(k)
	},
	ImportButton:        "Tuo valitut",
	ImportReviewAgain:   "Tarkista muutokset",
	ImportStartOver:     "Aloita alusta",
	ImportResultTitle:   func(ok, n int) string { return fmt.Sprintf("Tuotiin %d / %d", ok, n) },
	ImportNothingTicked: "Mitään ei ollut valittuna.",
	ImportDone: func(id int64, entries int, balance string) string {
		return fmt.Sprintf("tuotiin jäseneksi %d: %d tapahtumaa, saldo %s.", id, entries, balance)
	},
	ImportAlreadyDone:    "oli jo tuotu, mitään ei muutettu.",
	ImportOpenMember:     "Avaa jäsen",
	ImportMore:           "Tuo lisää",
	ImportIssue:          importIssueFI,
	ImportFeeName:        "Jäsenmaksu",
	ImportPaymentWord:    "Maksu",
	ImportAdjustmentWord: "Oikaisu",
	ImportDoorFeeName:    "Kulkuoikeus",
	ImportDoorSummary: func(door, keysOnly int) string {
		return fmt.Sprintf("%d %s oven avausoikeuden, koska maksu (15 tai 20 €) sisältää sen. %d %s SSH-avaimen ilman avausoikeutta; hallitus antaa sen käsin, jos kuuluu.",
			door, plural(door, "jäsen saa", "jäsentä saa"), keysOnly, plural(keysOnly, "jäsenellä on", "jäsenellä on"))
	},
	ImportFeeClass: func(c registry.FeeClass) string {
		switch c {
		case registry.BasicDiscounted:
			return "alennettu jäsenmaksu"
		case registry.BasicRegular:
			return "jäsenmaksu"
		case registry.DoorDiscounted:
			return "alennettu jäsenmaksu ja kulkuoikeus"
		case registry.DoorRegular:
			return "jäsenmaksu ja kulkuoikeus"
		}
		return "luokittelematon maksu"
	},
	ImportDoor: "Oven avausoikeus",
	ImportDoorFrom: func(from, until string) string {
		if until == "" {
			return from + " alkaen"
		}
		return from + " – " + until + " (päättynyt)"
	},
	ImportNoDoor: "ei",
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

	// Import
	Import:            "Import",
	ImportIntro:       "Drop files here, one or several hundred at once. Each file's kind is worked out from its content, not its name. Nothing is saved until you have reviewed the files.",
	ImportFiles:       "Files",
	ImportStatusFor:   "Status for member files",
	ImportStatusHelp:  "The old registry kept status as a directory, so the files do not say. It can be changed for each member on the review page.",
	ImportReviewFiles: "Review files",
	ImportAccepted:    "Accepted files",
	ImportKind:        importKindEN,
	ImportBankNote:    "Payments in the registry carry no bank identifier. So bank and Epassi payments credit members only from a day chosen on the first bank import, after the registry's last payment, and the registry import refuses payments from that day on. No payment is credited twice.",
	ImportNoFiles:     "No files were received.",
	ImportTooMany:     func(n int) string { return fmt.Sprintf("At most %d files at a time.", n) },
	ImportReviewTitle: func(n int) string {
		if n == 1 {
			return "Review 1 file"
		}
		return fmt.Sprintf("Review %d files", n)
	},
	ImportNotRecognised: "Not recognised",
	ImportReason:        importReasonEN,
	ImportReady:         "ready",
	ImportToCheck:       "check",
	ImportBlocked:       "cannot import",
	ImportAlready:       "already imported",
	ImportTick:          "Import this member",
	ImportDetails:       "Details",
	ImportStatus:        "Status",
	ImportFirstNames:    "First names",
	ImportLastName:      "Last name",
	ImportEndMonth:      "Ended",
	ImportFile:          "File",
	ImportFeeNow:        "Fee from now on",
	ImportFeeFrom:       func(fee, month string) string { return fee + " from " + month },
	ImportEmail:         "Email",
	ImportLanguageTown:  "Language · town",
	ImportLedgerCounts: func(c, p, a int) string {
		s := fmt.Sprintf("%d %s, %d %s", c, plural(c, "charge", "charges"), p, plural(p, "payment", "payments"))
		if a > 0 {
			s += fmt.Sprintf(", %d %s", a, plural(a, "adjustment", "adjustments"))
		}
		return s
	},
	ImportDoorKeys: "Door keys",
	ImportEntries:  func(n int) string { return fmt.Sprintf("All %d ledger entries", n) },
	ImportEntryKind: func(k registry.EntryKind) string {
		switch k {
		case registry.Charge:
			return "charge"
		case registry.Payment:
			return "payment"
		case registry.Adjustment:
			return "adjustment"
		}
		return string(k)
	},
	ImportButton:        "Import ticked",
	ImportReviewAgain:   "Review changes",
	ImportStartOver:     "Start over",
	ImportResultTitle:   func(ok, n int) string { return fmt.Sprintf("Imported %d of %d", ok, n) },
	ImportNothingTicked: "Nothing was ticked.",
	ImportDone: func(id int64, entries int, balance string) string {
		return fmt.Sprintf("imported as member %d: %d ledger entries, balance %s.", id, entries, balance)
	},
	ImportAlreadyDone:    "already imported, nothing changed.",
	ImportOpenMember:     "Open member",
	ImportMore:           "Import more",
	ImportIssue:          importIssueEN,
	ImportFeeName:        "Membership fee",
	ImportPaymentWord:    "Payment",
	ImportAdjustmentWord: "Adjustment",
	ImportDoorFeeName:    "Door access",
	ImportDoorSummary: func(door, keysOnly int) string {
		return fmt.Sprintf("%d %s door access, because their fee (15 or 20 €) pays for it. %d %s SSH keys but no door access; the board grants it by hand where it is due.",
			door, plural(door, "member gets", "members get"), keysOnly, plural(keysOnly, "member has", "members have"))
	},
	ImportFeeClass: func(c registry.FeeClass) string {
		switch c {
		case registry.BasicDiscounted:
			return "discounted membership"
		case registry.BasicRegular:
			return "membership"
		case registry.DoorDiscounted:
			return "discounted membership and door access"
		case registry.DoorRegular:
			return "membership and door access"
		}
		return "unclassified fee"
	},
	ImportDoor: "Door access",
	ImportDoorFrom: func(from, until string) string {
		if until == "" {
			return "from " + from
		}
		return from + " – " + until + " (ended)"
	},
	ImportNoDoor: "no",
}
