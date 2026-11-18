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

	// Door access
	DoorAccess:    "Kulkuoikeus",
	Credentials:   "Tunnisteet",
	NoCredentials: "Ei tunnisteita.",
	CredentialKind: func(kind string) string {
		switch kind {
		case "ssh":
			return "SSH-avain"
		case "nfc":
			return "NFC-tunniste"
		case "phone":
			return "Puhelinnumero"
		case "mxid":
			return "Matrix-tunnus"
		}
		return kind
	},
	CredentialValue:    "Tunniste",
	CredentialLabel:    "Nimi",
	CredentialState:    "Tila",
	CredentialActive:   "Käytössä",
	CredentialInactive: "Poistettu käytöstä",
	Deactivate:         "Poista käytöstä",
	AddCredential:      "Lisää tunniste",
	Capabilities:       "Oikeudet",
	NoCapabilities:     "Ei oikeuksia.",
	Capability:         "Oikeus",
	GrantedOn:          "Alkaen",
	RevokedOn:          "Päättynyt",
	Grant:              "Myönnä",
	Revoke:             "Peru",
	DoorError: func(code string) string {
		switch code {
		case "credential-invalid":
			return "Tunnistetta ei voitu lukea. SSH-avaimen pitää olla julkinen avain, esimerkiksi ssh-ed25519 AAAA…"
		case "credential-held":
			return "Tunniste on jo tällä tai toisella jäsenellä."
		case "capability-invalid":
			return "Oikeuden nimi on pieniä kirjaimia ja pisteitä, esimerkiksi door.unlock, ja päivän pitää olla oikea päivä."
		case "capability-held":
			return "Jäsenellä on jo tämä oikeus."
		case "not-found":
			return "Sitä ei löytynyt. Joku on ehkä muuttanut sitä juuri."
		}
		return "Muutosta ei tehty."
	},
	NoDoorUnlock: "Ovi ei aukea näillä tunnisteilla: jäsenellä ei ole tänään oikeutta door.unlock. Hallitus myöntää sen erikseen.",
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

	// Door access
	DoorAccess:    "Door access",
	Credentials:   "Credentials",
	NoCredentials: "No credentials.",
	CredentialKind: func(kind string) string {
		switch kind {
		case "ssh":
			return "SSH key"
		case "nfc":
			return "NFC tag"
		case "phone":
			return "Phone number"
		case "mxid":
			return "Matrix ID"
		}
		return kind
	},
	CredentialValue:    "Credential",
	CredentialLabel:    "Label",
	CredentialState:    "State",
	CredentialActive:   "Active",
	CredentialInactive: "Deactivated",
	Deactivate:         "Deactivate",
	AddCredential:      "Add credential",
	Capabilities:       "Capabilities",
	NoCapabilities:     "No capabilities.",
	Capability:         "Capability",
	GrantedOn:          "From",
	RevokedOn:          "Revoked",
	Grant:              "Grant",
	Revoke:             "Revoke",
	DoorError: func(code string) string {
		switch code {
		case "credential-invalid":
			return "That credential could not be read. An SSH key must be a public key, such as ssh-ed25519 AAAA…"
		case "credential-held":
			return "This member or another one already has that credential."
		case "capability-invalid":
			return "A capability is lower-case words joined by dots, such as door.unlock, and the day must be a real day."
		case "capability-held":
			return "The member already has that capability."
		case "not-found":
			return "It was not found. Someone may have just changed it."
		}
		return "Nothing was changed."
	},
	NoDoorUnlock: "These credentials do not open the door: the member does not have door.unlock today. The board grants it separately.",
}
