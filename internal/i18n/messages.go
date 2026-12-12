package i18n

import (
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/membership"
)

var fi = Messages{
	LanguageName: "Suomi",

	Members: "Jäsenet",
	MyPage:  "Oma sivu",
	SignIn:  "Kirjaudu sisään",
	SignOut: "Kirjaudu ulos",
	APIDocs: "API",
	Account: "Tili",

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
	NoMembers:    "Ei vielä jäseniä.",
	Name:         "Nimi",
	Reference:    "Viite",
	Fee:          "Maksu",
	Balance:      "Saldo",

	AllMembers:      "Kaikki jäsenet",
	OldReference:    func(ref string) string { return "vanha viite " + ref },
	Ledger:          "Tapahtumat",
	NoLedgerEntries: "Ei vielä tapahtumia.",
	Date:            "Päivä",
	Kind:            "Laji",
	Description:     "Selite",
	Amount:          "Summa",
	Invoices:        "Laskut",
	Invoice:         "Lasku",
	Due:             "Eräpäivä",
	InvoicePaid:     "Maksettu",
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
	// Directory
	Access:            "Tunnukset",
	AccessIntro:       "Tunnistautumispalvelun ryhmät, joita hallitaan täältä. Yhdistyksen muut palvelut lukevat näistä ryhmistä, kuka on jäsen ja kuka hallituksessa. Muutokset näkyvät muissa palveluissa, kun käyttäjä seuraavan kerran kirjautuu.",
	AccessAsAdmin:     "Olet tunnusten ylläpitäjä: voit muuttaa kaikkia alla olevia ryhmiä.",
	AccessAsBoard:     "Voit kutsua jäseniä ja muuttaa jäsenryhmiä. Hallitusryhmiä voivat muuttaa vain tunnusten ylläpitäjät.",
	DirectoryNotSetUp: "Tunnusten hallintaa ei ole otettu käyttöön tässä palvelussa. Ylläpito ottaa sen käyttöön komennolla kilta lab directory (katso README).",
	FindAccount:       "Etsi tunnus",
	FindAccountHint:   "nimi, käyttäjätunnus tai sähköposti",
	Search:            "Hae",
	NoAccountsMatch:   "Ei osumia.",
	Username:          "Käyttäjätunnus",
	Email:             "Sähköposti",
	FirstNames:        "Etunimet",
	LastName:          "Sukunimi",
	Member:            "Jäsen",
	NotLinked:         "ei yhdistetty",
	EmailNotVerified:  "sähköpostia ei vahvistettu",
	AccountDisabled:   "poistettu käytöstä",
	InviteNotAccepted: "kutsua ei hyväksytty",
	AddToGroup:        func(g string) string { return "Lisää ryhmään " + g },
	RemoveFromGroup:   func(g string) string { return "Poista ryhmästä " + g },
	NoSuchGroup: func(g string) string {
		return "Tunnistautumispalvelussa ei ole ryhmää " + g + ". Luo se siellä tai korjaa tämän palvelun ryhmäasetukset."
	},
	BoardTierNote:     "Hallitusryhmä: antaa pääsyn kaikkien jäsenten tietoihin täällä. Vain tunnusten ylläpitäjät voivat muuttaa sitä.",
	NobodyInGroup:     "Ryhmässä ei ole vielä ketään.",
	InviteTitle:       "Kutsu uusi käyttäjä",
	InviteMemberHint:  "Jos kutsuttava on jo jäsen, kutsu hänet jäsensivulta, niin tunnus yhdistetään hänen jäsentietoihinsa.",
	InviteButton:      "Luo tunnus ja lähetä kutsu",
	InviteHelp:        "Kutsuttu saa sähköpostiin linkin, jolla hän valitsee itse salasanansa. Käyttäjätunnus voi näkyä muissa palveluissa, joten valitse se huolella.",
	SameAsEmail:       "sama kuin sähköposti",
	ResendInvite:      "Lähetä kutsu uudelleen",
	SendPasswordReset: "Lähetä salasanan vaihtolinkki",
	RecentChanges:     "Viimeisimmät muutokset",
	ChangedAt:         "Milloin (UTC)",
	ChangedBy:         "Kuka",
	Change:            "Mitä",
	ChangeText: func(action, target, group string) string {
		switch action {
		case "invite":
			return "kutsui käyttäjän " + target
		case "resend_invite":
			return "lähetti kutsun uudelleen käyttäjälle " + target
		case "add_group":
			return "lisäsi käyttäjän " + target + " ryhmään " + group
		case "remove_group":
			return "poisti käyttäjän " + target + " ryhmästä " + group
		case "link":
			return "yhdisti tunnuksen " + target + " jäseneen"
		case "unlink":
			return "irrotti tunnuksen " + target + " jäsenestä"
		}
		return action + " " + target
	},
	SingleSignOn:       "Kertakirjautuminen",
	SSONotSetUp:        "Tunnusten hallintaa ei ole otettu käyttöön, joten tunnuksen voi yhdistää vain sen tunnisteella.",
	SSONoAccount:       "Jäseneen ei ole yhdistetty tunnusta.",
	MissingAccount:     "Puuttuva tunnus",
	MissingAccountBody: "Jäseneen on yhdistetty tunnus, jota tunnistautumispalvelussa ei enää ole.",
	OtherIssuer:        func(iss string) string { return "toisesta tunnistautumispalvelusta: " + iss },
	Unlink:             "Irrota",
	CandidatesIntro:    "Tunnistautumispalvelussa on jo tunnus tämän jäsenen sähköpostilla. Jos se on hänen, yhdistä se:",
	LinkToMember:       "Yhdistä tähän jäseneen",
	LinkByIDLabel:      "Onko hänellä jo tunnus? Liitä tunniste, jonka hän näkee kirjautuessaan tänne",
	Link:               "Yhdistä",
	SearchToLink:       "Tai etsi tunnus ja yhdistä se",
	AdminsOnly:         "vain tunnusten ylläpitäjät",
	InGroup:            "kyllä",
	NotInGroup:         "ei",
	KeycloakFailed:     func(err string) string { return "Tunnistautumispalveluun ei saatu yhteyttä: " + err },
	MayNotManage:       func(g string) string { return "Et voi muuttaa ryhmän " + g + " jäseniä." },
	OnlyBoardLinks:     "Vain hallitus voi yhdistää tunnuksia jäseniin.",
	BadRequest:         "Virheellinen pyyntö.",
	FlashNotSetUp:      "Tunnusten hallintaa ei ole otettu käyttöön.",
	FlashNoAccount:     "Tunnusta ei enää ole.",
	FlashAdded:         func(u, g string) string { return "Lisättiin " + u + " ryhmään " + g + "." },
	FlashRemoved:       func(u, g string) string { return "Poistettiin " + u + " ryhmästä " + g + "." },
	FlashBadEmail:      "Sähköpostiosoite ei näytä oikealta.",
	FlashNamesRequired: "Etu- ja sukunimi tarvitaan.",
	FlashNoMember:      "Jäsentä ei ole.",
	FlashAccountExists: func(forMember bool) string {
		if forMember {
			return "Samalla käyttäjätunnuksella tai sähköpostilla on jo tunnus. Yhdistä se olemassa oleva tunnus."
		}
		return "Samalla käyttäjätunnuksella tai sähköpostilla on jo tunnus. Etsi se yllä."
	},
	FlashCreated:     func(u string) string { return "Luotiin tunnus " + u },
	FlashEmailed:     func(e string) string { return " ja lähetettiin kutsu osoitteeseen " + e },
	FlashGroups:      func(g string) string { return ", ryhmät: " + g },
	FlashButProblems: func(p string) string { return " Mutta: " + p + "." },
	ProblemLink:      func(err string) string { return "jäseneen yhdistäminen epäonnistui (" + err + ")" },
	ProblemGroup:     func(g, err string) string { return "ryhmään " + g + " lisääminen epäonnistui (" + err + ")" },
	ProblemEmail: func(err string) string {
		return "kutsun lähettäminen epäonnistui (" + err + "); tarkista tunnistautumispalvelun sähköpostiasetukset ja lähetä kutsu uudelleen"
	},
	FlashResent:        func(e string) string { return "Lähetettiin osoitteeseen " + e + " linkki salasanan asettamiseen." },
	FlashNoEmail:       func(u string) string { return "Tunnuksella " + u + " ei ole sähköpostiosoitetta." },
	FlashNotOurs:       "Tunnus ei ole missään täältä hallituista ryhmistä eikä yhdistetty jäseneen, joten sille ei lähetetä mitään täältä.",
	FlashLinked:        func(u string) string { return "Tunnus " + u + " yhdistettiin tähän jäseneen." },
	FlashAlreadyLinked: "Tunnus on jo yhdistetty jäseneen.",
	FlashNotAnID:       "Tämä ei ole tunnisteen näköinen.",
	FlashUnlinked:      "Tunnus irrotettiin. Tunnus ja sen ryhmät tunnistautumispalvelussa pysyvät ennallaan; se ei vain enää näe tämän jäsenen tietoja.",
	FlashWasNotLinked:  "Tunnusta ei ollut yhdistetty tähän jäseneen.",
	FlashNoSignIn:      "Kirjautumista ei ole otettu käyttöön, joten tunnuksia ei voi yhdistää.",

	// Member management
	FeeName:            "Jäsenmaksu",
	AddMember:          "Lisää jäsen",
	NewMember:          "Uusi jäsen",
	NewMemberHelp:      "Nimi riittää. Hakija ei ole vielä jäsen, eikä häntä laskuteta ennen kuin hän liittyy. Maksu alkaa oletuksena liittymistä seuraavan kuun alusta.",
	Nick:               "Nimimerkki",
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
	EditDetails:        "Muokkaa tietoja",
	ChangeStatus:       "Muuta tilaa",
	StatusHelp:         "Jäsen-tila aloittaa jäsenyyden annettuna päivänä, muut tilat päättävät sen. Tyhjä päivä on tämä päivä. Päättymispäivälle osuva maksu veloitetaan vielä.",
	ChangeFee:          "Muuta maksua",
	FeeHelp:            "Jo veloitetut maksut pysyvät ennallaan. Uutta summaa käytetään ensimmäisestä maksusta, joka osuu tälle päivälle tai sen jälkeen.",
	FeeAmount:          "Uusi summa",
	EffectiveFrom:      "Alkaen",
	WhichCharge:        "Mikä maksu",
	Note:               "Huomautus",
	RecordPayment:      "Kirjaa maksu",
	PaymentPlaceholder: "Tilisiirto, käteinen…",
	NoInvoice:          "Vanhimmat maksamattomat ensin",
	AdjustmentHelp:     "Rahastonhoitajalle: kirjaus, jolle muut toiminnot eivät sovi. Positiivinen summa on jäsenen hyväksi, negatiivinen lisää maksettavaa. Vastatili on oletuksena jäsenmaksutuotot.",
	OtherAccount:       "Vastatili",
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
			return "Maksu tai korjaus"
		case "reverse":
			return "Kumoaminen"
		case "suspense-resolved":
			return "Kohdistettu maksu"
		case "add_credential":
			return "Tunniste lisätty"
		case "request_credential":
			return "Tunniste lähetetty hyväksyttäväksi"
		case "approve_credential":
			return "Tunniste hyväksytty"
		case "withdraw_credential":
			return "Tunnistepyyntö poistettu"
		case "deactivate_credential":
			return "Tunniste poistettu käytöstä"
		case "grant_capability":
			return "Oikeus myönnetty"
		case "revoke_capability":
			return "Oikeus peruttu"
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
	PaymentPositive:  "Maksu ei voi olla negatiivinen. Rahan palautus kirjataan maksun riviltä: Palauta.",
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
		case "credential-kind":
			return "Yhdistys ei ota vastaan tämän tyyppisiä tunnisteita."
		case "not-found":
			return "Sitä ei löytynyt. Joku on ehkä muuttanut sitä juuri."
		}
		return "Muutosta ei tehty."
	},
	NoDoorUnlock:       "Ovi ei aukea näillä tunnisteilla: jäsenellä ei ole tänään oikeutta door.unlock. Hallitus myöntää sen erikseen.",
	CredentialPending:  "Odottaa hyväksyntää",
	Approve:            "Hyväksy",
	Reject:             "Hylkää",
	Withdraw:           "Peru",
	CredentialsWaiting: "Hyväksyntää odottavat tunnisteet",
	YourDoorAccess: func(opens bool) string {
		if opens {
			return "Kyllä"
		}
		return "Ei"
	},
	YourDoorLocked: "Tunnisteesi eivät vielä avaa ovea: hallitus ei ole antanut sinulle kulkuoikeutta.",
	NeedsApproval:  "Hallitus hyväksyy uuden tunnisteen ennen kuin sillä pääsee sisään.",
	NoKindsTaken:   "Yhdistys ei ota vastaan yhtään tunnistetyyppiä. Ne valitaan asetuksista.",

	Settings:          "Asetukset",
	SettingsIntro:     "Muutokset tulevat voimaan heti, ja jokainen kirjataan alle.",
	General:           "Yhdistys",
	DefaultLanguage:   "Oletuskieli",
	TimeZone:          "Aikavyöhyke",
	TimeZoneHelp:      "Ratkaisee, mikä päivä on tänään: milloin maksut erääntyvät ja oikeudet alkavat. Esimerkiksi Europe/Helsinki.",
	KindsTaken:        "Tunnisteet, joita ovi ottaa vastaan",
	KindsHelp:         "Hallitus ja jäsenet voivat lisätä vain näitä. Muut jo lisätyt tunnisteet säilyvät.",
	ProviderRoles:     "Roolit tunnistuspalvelussa",
	ProviderRolesHelp: "Välilyönnein eroteltuina. Asiakasohjelman rooli kirjoitetaan client:role.",
	BoardRoles:        "Hallituksen roolit",
	APIClients:        "API:n asiakasohjelmat",
	DoorRoles:         "Oven roolit",
	DoorRolesHelp:     "Saavat vain kysyä, avaako tunniste oven. Tyhjä: vain hallitus.",
	MemberGroups:      "Jäsenryhmät, joita hallitus hallinnoi",
	BoardGroups:       "Ryhmät, joita vain ylläpitäjät hallinnoivat",
	AdminRoles:        "Ylläpitäjien roolit",
	GroupsHelp:        "Ryhmien polut pilkuin eroteltuina, esimerkiksi /members.",
	InviteHours:       "Kutsulinkki toimii (tuntia)",
	Deployment:        "Asennuksessa asetettu",
	DeploymentHelp:    "Näitä muutetaan komennoilla kilta lab add, lab signin ja lab directory tai palvelimen ympäristömuuttujilla. Salaisuuksia ei näytetä.",
	Addresses:         "Osoitteet",
	Issuer:            "Tunnistuspalvelu",
	SignInClient:      "Kirjautumisen asiakasohjelma",
	Scopes:            "Laajuudet",
	DirectoryClient:   "Tunnusten hallinnan asiakasohjelma",
	NotSet:            "ei asetettu",
	Saved:             "Tallennettu.",
	Setting:           "Asetus",
	Was:               "Oli",
	Now:               "Nyt",
	OnlyAdminsChange:  "Näitä muuttavat tunnusten ylläpitäjät.",
	SettingError: func(code string) string {
		switch code {
		case "name":
			return "Nimessä pitää olla 1–100 merkkiä."
		case "language":
			return "Tuntematon kieli."
		case "time_zone":
			return "Tuntematon aikavyöhyke. Käytä nimeä kuten Europe/Helsinki."
		case "kind":
			return "Tuntematon tunnistetyyppi."
		case "role":
			return "Roolin tai asiakasohjelman nimessä ei voi olla lainausmerkkejä tai merkkejä < >."
		case "groups":
			return "Sama ryhmä ei voi olla sekä jäsenryhmä että ylläpitäjien ryhmä."
		case "lifespan":
			return "Kutsun pitää olla voimassa tunnista 90 päivään."
		case "board_lockout":
			return "Et olisi enää hallituksessa näillä rooleilla. Pyydä jotakuta toista tekemään muutos."
		case "admin_lockout":
			return "Et olisi enää ylläpitäjä näillä rooleilla. Pyydä jotakuta toista tekemään muutos."
		}
		return "Asetusta ei tallennettu."
	},

	Summary:             "Yhteenveto",
	Actions:             "Toiminnot",
	Overview:            "Yleiskatsaus",
	MoneyGroup:          "Talous",
	MembershipGroup:     "Jäsenyys",
	RecordPaymentByHand: "Kirjaa maksu käsin",
	GrantCapability:     "Myönnä oikeus",
	Cancel:              "Peruuta",
	OpenInvoices:        "Avoimet laskut",
	AllEntries:          func(n int) string { return "Kaikki " + strconv.Itoa(n) + " tapahtumaa" },
	DoorSummary: func(active int, opens bool) string {
		switch {
		case active == 0 && opens:
			return "Oikeus door.unlock, ei tunnisteita"
		case active == 0:
			return "Ei tunnisteita"
		case opens && active == 1:
			return "Ovi aukeaa yhdellä tunnisteella"
		case opens:
			return "Ovi aukeaa " + strconv.Itoa(active) + " tunnisteella"
		}
		return "Ovi ei aukea: ei oikeutta door.unlock"
	},
	Owes:         "Maksamatta",
	YouOwe:       "Sinulla on maksamatta",
	PaidAhead:    "Ennakkoa",
	YouPaidAhead: "Sinulla on ennakkoa",
	AllPaid:      "Kaikki maksettu",
	UnpaidSince:  "Maksamatta alkaen",
	PaidThrough:  "Maksettu asti",
	PaidThroughEnd: func(month string) string {
		name, year, _ := strings.Cut(month, " ")
		return name + "n " + year + " loppuun"
	},
	PaidLabel:      "Maksettu",
	NextFee:        "Seuraava maksu",
	NextFeeOn:      func(amount, day string) string { return amount + " € " + day },
	FromCredit:     "maksettu jo ennakosta",
	OweMoney:       "Maksamatta",
	OwedToLab:      "Saatavaa yhteensä",
	PaidAheadTotal: "Ennakkoja yhteensä",
	NotDueYet:      "ei vielä erääntynyt",

	OwesAfter:  func(amount string) string { return "maksamatta " + amount },
	AheadAfter: func(amount string) string { return "ennakkoa " + amount },
	PaidUp:     "kaikki maksettu",
	SinceJoining: func(charged, paid string) string {
		return "Liittymisestä asti: veloitettu " + charged + " €, maksettu " + paid + " €."
	},
	PaymentReceived: "Maksu saapunut",
	DiscountLine:    "Alennus",
	WrittenOffLine:  "Jätetty perimättä",
	CancelledLine:   "Peruttu",
	RefundLine:      "Palautus",
	MovedTo:         func(name string) string { return "Maksu siirretty jäsenelle " + name },
	MovedFrom:       func(name string) string { return "Maksu siirretty jäseneltä " + name },
	UndoOf:          func(title string) string { return "Kumottu: " + title },
	CancelOf:        func(title string) string { return "Peruttu: " + title },
	Receipt:         func(n string) string { return "kuitti " + n },
	About:           func(title string) string { return "koskee: " + title },
	InvoiceNo:       func(n string) string { return "lasku " + n },
	Unpaid:          "maksamatta",
	UnpaidPart:      func(amount string) string { return "maksamatta " + amount },
	NoteUndone:      func(day string) string { return "kumottu " + day },
	NoteCancelled:   func(day string) string { return "peruttu " + day },
	NoteDiscount:    func(amount, day string) string { return "alennus " + amount + " " + day },
	NoteWrittenOff:  func(amount, day string) string { return "jätetty perimättä " + amount + " " + day },
	NoteRefunded:    func(amount, day string) string { return "palautettu " + amount + " " + day },
	NoteMoved:       func(name, day string) string { return "siirretty jäsenelle " + name + " " + day },

	RefundAction:     "Palauta",
	UndoAction:       "Kumoa",
	WrongMember:      "Väärä jäsen",
	WithSelected:     "Valituille maksuille:",
	CancelAction:     "Peru",
	WriteOffAction:   "Jätä perimättä",
	DiscountAction:   "Alennus",
	SelectLine:       func(title string) string { return "Valitse: " + title },
	StillToPay:       "Maksamatta",
	PayWithReference: "Maksa viitteellä",

	TaskCancelFees:      "Peru maksuja",
	CancelFeesHelp:      "Näitä ei veloiteta lainkaan, ei nyt eikä myöhemmin. Jos niitä on jo maksettu, raha jää ennakoksi.",
	TaskWriteOffFees:    "Jätä maksuja perimättä",
	WriteOffFeesHelp:    "Jäsen ei maksa näitä, eikä niitä enää peritä. Kustakin jätetään perimättä vain se, mitä on yhä maksamatta.",
	TaskDiscount:        "Anna alennus",
	DiscountHelp:        "Pienentää kunkin valitun maksun summaa. Jos maksu on jo maksettu, alennus jää ennakoksi.",
	DiscountEach:        "Alennus kustakin",
	EurosEach:           "€ kustakin",
	Percent:             "%",
	TaskRefund:          "Palauta maksu",
	RefundHelp:          "Kirjaa raha, jonka yhdistys maksoi takaisin pankkitililtä. Tee siirto ensin pankissa. Mitä maksu kattoi, on taas maksamatta, ellei jäsenellä ollut ennakkoa.",
	AtMost:              func(amount string) string { return "Enintään " + amount + " €." },
	TaskUndo:            "Kumoa",
	UndoHelp:            "Mitään ei poisteta. Kumoaminen lisää rivin, joka mitätöi tämän, joten tapahtumista näkee yhä mitä tapahtui. Kumottua kuukausimaksua ei veloiteta uudelleen.",
	TaskMove:            "Siirrä maksu oikealle jäsenelle",
	MoveHelp:            "Kun maksu kirjattiin väärälle jäsenelle: se siirtyy valitsemallesi jäsenelle, ja mitä se kattoi täällä, on taas maksamatta. Pankkitiliin tämä ei vaikuta.",
	MoveTo:              "Kenen maksu on?",
	TaskCancelInvoice:   "Peru lasku",
	CancelInvoiceHelp:   "Mitä laskulla on maksamatta, perutaan: sitä ei olisi pitänyt laskuttaa.",
	TaskWriteOffInvoice: "Jätä lasku perimättä",
	WriteOffInvoiceHelp: "Jäsen ei maksa laskua, eikä sitä enää peritä. Vain se, mitä on maksamatta, jätetään perimättä.",
	TaskCharge:          "Lisämaksu",
	ChargeHelp:          "Kasvattaa jäsenen maksettavaa: kurssi, lokero, kadonnut avain. Maksetaan kuten muutkin maksut.",
	WhatFor:             "Mistä",
	ChargePlaceholder:   "Arduino-kurssi",
	TaskOther:           "Muu kirjaus",
	TaskMatch:           "Kohdista maksu",
	MatchHelp:           "Pankista tuodut maksut, joita ei voitu kohdistaa kenellekään, odottavat tässä. Valitse se, joka on tämän jäsenen.",
	NoUnmatched:         "Kohdistamattomia maksuja ei ole.",
	BankMessage:         "Viesti",
	ItIsTheirs:          "Maksu on tämän jäsenen",
	Total:               "Yhteensä",
	ReceivedOn:          "Saapunut",
	How:                 "Miten",
	WhatItPays:          "Mitä maksu kattaa",
	PaymentHelp:         "Maksu kattaa vanhimmat maksamattomat ensin. Jos se on velkaa suurempi, loput jää ennakoksi tuleviin maksuihin.",

	PickFees:       "Valitse ensin vähintään yksi maksu.",
	PickPayment:    "Valitse ensin maksu.",
	PickMember:     "Valitse jäsen, jonka maksu on.",
	NothingOwedOn:  "Niissä ei ole mitään maksamatta.",
	NothingLeft:    "Siitä ei ole enää mitään jäljellä.",
	MoreThanLeft:   func(amount string) string { return "Se on enemmän kuin mitä on jäljellä (" + amount + " €)." },
	NotThisWay:     "Tätä riviä ei voi muuttaa näin.",
	AlreadyMatched: "Maksu on jo kohdistettu.",
}

var en = Messages{
	LanguageName: "English",

	Members: "Members",
	MyPage:  "My page",
	SignIn:  "Sign in",
	SignOut: "Sign out",
	APIDocs: "API",
	Account: "Account",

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
	NoMembers:    "No members yet.",
	Name:         "Name",
	Reference:    "Reference",
	Fee:          "Fee",
	Balance:      "Balance",

	AllMembers:      "All members",
	OldReference:    func(ref string) string { return "old reference " + ref },
	Ledger:          "Transactions",
	NoLedgerEntries: "Nothing yet.",
	Date:            "Date",
	Kind:            "Kind",
	Description:     "Description",
	Amount:          "Amount",
	Invoices:        "Invoices",
	Invoice:         "Invoice",
	Due:             "Due",
	InvoicePaid:     "Paid",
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
	// Directory
	Access:            "Access",
	AccessIntro:       "Groups at the sign-in provider, managed from here. The lab's other services read these groups to know who is a member and who is on the board. Changes reach other services at the person's next sign-in.",
	AccessAsAdmin:     "You are a directory administrator: you can change every group below.",
	AccessAsBoard:     "You can invite members and change the member groups. Only directory administrators can change board groups.",
	DirectoryNotSetUp: "Account administration is not set up for this lab. Whoever runs Kilta sets it up with kilta lab directory (see the README).",
	FindAccount:       "Find an account",
	FindAccountHint:   "name, username or email",
	Search:            "Search",
	NoAccountsMatch:   "No accounts match.",
	Username:          "Username",
	Email:             "Email",
	FirstNames:        "First names",
	LastName:          "Last name",
	Member:            "Member",
	NotLinked:         "not linked",
	EmailNotVerified:  "email not verified",
	AccountDisabled:   "disabled",
	InviteNotAccepted: "invitation not accepted",
	AddToGroup:        func(g string) string { return "Add to " + g },
	RemoveFromGroup:   func(g string) string { return "Remove from " + g },
	NoSuchGroup: func(g string) string {
		return "The sign-in provider has no group " + g + ". Create it there, or fix this lab's group settings."
	},
	BoardTierNote:     "Board group: grants access to every member's details here. Only directory administrators can change it.",
	NobodyInGroup:     "Nobody yet.",
	InviteTitle:       "Invite someone new",
	InviteMemberHint:  "To invite someone who is already a member, use the single sign-on section on their page instead, so the account is linked to them.",
	InviteButton:      "Create account and send invitation",
	InviteHelp:        "They get an email with a link where they choose their own password. The username may be what other services show, so pick it with care.",
	SameAsEmail:       "same as email",
	ResendInvite:      "Resend invitation",
	SendPasswordReset: "Send password reset",
	RecentChanges:     "Recent changes",
	ChangedAt:         "When (UTC)",
	ChangedBy:         "By",
	Change:            "What",
	ChangeText: func(action, target, group string) string {
		switch action {
		case "invite":
			return "invited " + target
		case "resend_invite":
			return "resent the invitation to " + target
		case "add_group":
			return "added " + target + " to " + group
		case "remove_group":
			return "removed " + target + " from " + group
		case "link":
			return "linked " + target + " to member"
		case "unlink":
			return "unlinked " + target + " from member"
		}
		return action + " " + target
	},
	SingleSignOn:       "Single sign-on",
	SSONotSetUp:        "Account administration is not set up, so an account can only be linked by its ID.",
	SSONoAccount:       "Not linked to an account.",
	MissingAccount:     "Missing account",
	MissingAccountBody: "Linked to an account the sign-in provider no longer has.",
	OtherIssuer:        func(iss string) string { return "from another sign-in provider: " + iss },
	Unlink:             "Unlink",
	CandidatesIntro:    "An account with this member's email already exists. If it is theirs, link it:",
	LinkToMember:       "Link to this member",
	LinkByIDLabel:      "Already has an account? Paste the ID they see when they sign in here",
	Link:               "Link",
	SearchToLink:       "Or find an account and link it",
	AdminsOnly:         "directory administrators only",
	InGroup:            "yes",
	NotInGroup:         "no",
	KeycloakFailed:     func(err string) string { return "Could not reach the sign-in provider: " + err },
	MayNotManage:       func(g string) string { return "You may not change who is in " + g + "." },
	OnlyBoardLinks:     "Only the board can link accounts to members.",
	BadRequest:         "Malformed request.",
	FlashNotSetUp:      "Account administration is not set up.",
	FlashNoAccount:     "That account no longer exists.",
	FlashAdded:         func(u, g string) string { return "Added " + u + " to " + g + "." },
	FlashRemoved:       func(u, g string) string { return "Removed " + u + " from " + g + "." },
	FlashBadEmail:      "That does not look like an email address.",
	FlashNamesRequired: "First and last name are required.",
	FlashNoMember:      "No such member.",
	FlashAccountExists: func(forMember bool) string {
		if forMember {
			return "There is already an account with that username or email. Link the existing account instead."
		}
		return "There is already an account with that username or email. Search for it above."
	},
	FlashCreated:     func(u string) string { return "Created " + u },
	FlashEmailed:     func(e string) string { return " and emailed an invitation to " + e },
	FlashGroups:      func(g string) string { return ", groups: " + g },
	FlashButProblems: func(p string) string { return " But " + p + "." },
	ProblemLink:      func(err string) string { return "linking to the member failed (" + err + ")" },
	ProblemGroup:     func(g, err string) string { return "adding to " + g + " failed (" + err + ")" },
	ProblemEmail: func(err string) string {
		return "the invitation email failed (" + err + "); check the provider's email settings, then resend it"
	},
	FlashResent:        func(e string) string { return "Emailed " + e + " a link to set their password." },
	FlashNoEmail:       func(u string) string { return u + " has no email address." },
	FlashNotOurs:       "That account is in none of the groups managed here and linked to no member, so nothing is sent to it from here.",
	FlashLinked:        func(u string) string { return "Linked " + u + " to this member." },
	FlashAlreadyLinked: "That account is already linked to a member.",
	FlashNotAnID:       "That does not look like an account ID.",
	FlashUnlinked:      "Unlinked. The account and its groups are unchanged; it just no longer sees this member.",
	FlashWasNotLinked:  "That account was not linked to this member.",
	FlashNoSignIn:      "Sign-in is not set up, so accounts cannot be linked.",

	// Member management
	FeeName:            "Membership",
	AddMember:          "Add member",
	NewMember:          "New member",
	NewMemberHelp:      "A name is enough. An applicant is not a member yet and is not charged until they join. The fee starts on the 1st of the month after joining unless you say otherwise.",
	Nick:               "Nick",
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
	EditDetails:        "Edit details",
	ChangeStatus:       "Change status",
	StatusHelp:         "Becoming a member starts a membership on the day; the other statuses end it. An empty date is today. A charge falling on the last day is still charged.",
	ChangeFee:          "Change fee",
	FeeHelp:            "Fees already charged stay as they were. The new amount is used from the first fee on or after this date.",
	FeeAmount:          "New amount",
	EffectiveFrom:      "From",
	WhichCharge:        "Which charge",
	Note:               "Note",
	RecordPayment:      "Record a payment",
	PaymentPlaceholder: "Bank transfer, cash…",
	NoInvoice:          "The oldest unpaid first",
	AdjustmentHelp:     "For the treasurer: an entry none of the other tasks fits. A positive amount is in the member's favour, a negative one adds to what they owe. The other account is membership fee income unless you pick another.",
	OtherAccount:       "Other account",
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
			return "Payment or correction"
		case "reverse":
			return "Undo"
		case "suspense-resolved":
			return "Payment matched"
		case "add_credential":
			return "Credential added"
		case "request_credential":
			return "Credential sent in for approval"
		case "approve_credential":
			return "Credential approved"
		case "withdraw_credential":
			return "Credential request removed"
		case "deactivate_credential":
			return "Credential deactivated"
		case "grant_capability":
			return "Capability granted"
		case "revoke_capability":
			return "Capability revoked"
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
	PaymentPositive:  "A payment can't be negative. To pay money back, use Refund on the payment's line.",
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
		case "credential-kind":
			return "The lab does not take this kind of credential."
		case "not-found":
			return "It was not found. Someone may have just changed it."
		}
		return "Nothing was changed."
	},
	NoDoorUnlock:       "These credentials do not open the door: the member does not have door.unlock today. The board grants it separately.",
	CredentialPending:  "Waiting for approval",
	Approve:            "Approve",
	Reject:             "Reject",
	Withdraw:           "Withdraw",
	CredentialsWaiting: "Credentials waiting for approval",
	YourDoorAccess: func(opens bool) string {
		if opens {
			return "Yes"
		}
		return "No"
	},
	YourDoorLocked: "Your credentials do not open the door yet: the board has not given you door access.",
	NeedsApproval:  "The board approves a new credential before it opens the door.",
	NoKindsTaken:   "The lab takes no kind of credential. They are chosen in the settings.",

	Settings:          "Settings",
	SettingsIntro:     "Changes take effect at once, and each one is recorded below.",
	General:           "The lab",
	DefaultLanguage:   "Default language",
	TimeZone:          "Time zone",
	TimeZoneHelp:      "Decides what day it is today: when fees fall due and grants start. For example Europe/Helsinki.",
	KindsTaken:        "Credentials the door takes",
	KindsHelp:         "The board and members can add only these. Credentials of other kinds already added are kept.",
	ProviderRoles:     "Roles at the sign-in provider",
	ProviderRolesHelp: "Separated by spaces. A client role is written client:role.",
	BoardRoles:        "Board roles",
	APIClients:        "API clients",
	DoorRoles:         "Door roles",
	DoorRolesHelp:     "May only ask whether a credential opens the door. Empty: only the board.",
	MemberGroups:      "Member groups the board manages",
	BoardGroups:       "Groups only administrators manage",
	AdminRoles:        "Administrator roles",
	GroupsHelp:        "Group paths separated by commas, such as /members.",
	InviteHours:       "An invitation's link works for (hours)",
	Deployment:        "Set when Kilta is deployed",
	DeploymentHelp:    "These change with kilta lab add, lab signin and lab directory, or the server's environment. Secrets are never shown.",
	Addresses:         "Addresses",
	Issuer:            "Sign-in provider",
	SignInClient:      "Sign-in client",
	Scopes:            "Scopes",
	DirectoryClient:   "Account administration client",
	NotSet:            "not set",
	Saved:             "Saved.",
	Setting:           "Setting",
	Was:               "Was",
	Now:               "Now",
	OnlyAdminsChange:  "Account administrators change these.",
	SettingError: func(code string) string {
		switch code {
		case "name":
			return "The name must be 1 to 100 characters."
		case "language":
			return "No such language."
		case "time_zone":
			return "No such time zone. Use a name like Europe/Helsinki."
		case "kind":
			return "No such kind of credential."
		case "role":
			return "A role or client name cannot contain quotes or < >."
		case "groups":
			return "A group cannot be both a member group and an administrators' group."
		case "lifespan":
			return "An invitation must last from an hour to 90 days."
		case "board_lockout":
			return "With these roles you would no longer be on the board. Ask someone else to make this change."
		case "admin_lockout":
			return "With these roles you would no longer be an administrator. Ask someone else to make this change."
		}
		return "The setting was not saved."
	},

	Summary:             "Summary",
	Actions:             "Actions",
	Overview:            "Overview",
	MoneyGroup:          "Money",
	MembershipGroup:     "Membership",
	RecordPaymentByHand: "Record a payment by hand",
	GrantCapability:     "Grant a capability",
	Cancel:              "Cancel",
	OpenInvoices:        "Open invoices",
	AllEntries:          func(n int) string { return "All " + strconv.Itoa(n) + " transactions" },
	DoorSummary: func(active int, opens bool) string {
		switch {
		case active == 0 && opens:
			return "Has door.unlock, no credentials"
		case active == 0:
			return "No credentials"
		case opens && active == 1:
			return "Opens the door with one credential"
		case opens:
			return "Opens the door with " + strconv.Itoa(active) + " credentials"
		}
		return "Cannot open the door: no door.unlock"
	},
	Owes:           "Owes",
	YouOwe:         "You owe",
	PaidAhead:      "Paid in advance",
	YouPaidAhead:   "You have paid in advance",
	AllPaid:        "All paid",
	UnpaidSince:    "Unpaid since",
	PaidThrough:    "Paid through",
	PaidThroughEnd: func(month string) string { return month },
	PaidLabel:      "Paid through",
	NextFee:        "Next fee",
	NextFeeOn:      func(amount, day string) string { return amount + " on " + day },
	FromCredit:     "already paid from credit",
	OweMoney:       "Owe money",
	OwedToLab:      "Owed to the lab",
	PaidAheadTotal: "Paid in advance",
	NotDueYet:      "not due yet",

	OwesAfter:       func(amount string) string { return "owes " + amount },
	AheadAfter:      func(amount string) string { return amount + " ahead" },
	PaidUp:          "paid up",
	SinceJoining:    func(charged, paid string) string { return "Since joining: charged " + charged + ", paid " + paid + "." },
	PaymentReceived: "Payment received",
	DiscountLine:    "Discount",
	WrittenOffLine:  "Written off",
	CancelledLine:   "Cancelled",
	RefundLine:      "Refund",
	MovedTo:         func(name string) string { return "Payment moved to " + name },
	MovedFrom:       func(name string) string { return "Payment moved from " + name },
	UndoOf:          func(title string) string { return "Undone: " + title },
	CancelOf:        func(title string) string { return "Cancelled: " + title },
	Receipt:         func(n string) string { return "receipt " + n },
	About:           func(title string) string { return "for " + title },
	InvoiceNo:       func(n string) string { return "invoice " + n },
	Unpaid:          "unpaid",
	UnpaidPart:      func(amount string) string { return "unpaid " + amount },
	NoteUndone:      func(day string) string { return "undone " + day },
	NoteCancelled:   func(day string) string { return "cancelled " + day },
	NoteDiscount:    func(amount, day string) string { return "discount " + amount + " on " + day },
	NoteWrittenOff:  func(amount, day string) string { return "written off " + amount + " on " + day },
	NoteRefunded:    func(amount, day string) string { return "refunded " + amount + " on " + day },
	NoteMoved:       func(name, day string) string { return "moved to " + name + " on " + day },

	RefundAction:     "Refund",
	UndoAction:       "Undo",
	WrongMember:      "Wrong member",
	WithSelected:     "With the selected fees:",
	CancelAction:     "Cancel",
	WriteOffAction:   "Write off",
	DiscountAction:   "Discount",
	SelectLine:       func(title string) string { return "Select " + title },
	StillToPay:       "Still to pay",
	PayWithReference: "Pay with reference",

	TaskCancelFees:      "Cancel fees",
	CancelFeesHelp:      "They are not charged at all, now or later. What was paid for them becomes credit.",
	TaskWriteOffFees:    "Write off fees",
	WriteOffFeesHelp:    "They won't pay these, and the lab stops asking. Only what is still owed on each is written off.",
	TaskDiscount:        "Give a discount",
	DiscountHelp:        "Takes part of each selected fee off what they owe. If a fee was paid already, the discount becomes credit.",
	DiscountEach:        "Discount on each",
	EurosEach:           "€ each",
	Percent:             "%",
	TaskRefund:          "Refund a payment",
	RefundHelp:          "Record money the lab paid back from the bank account. Do the transfer in the bank first. What the payment paid for is unpaid again, unless they had credit.",
	AtMost:              func(amount string) string { return "At most " + amount + "." },
	TaskUndo:            "Undo",
	UndoHelp:            "Nothing is deleted. Undoing adds a line that cancels this one, so the statement still shows what happened. An undone monthly fee is not charged again.",
	TaskMove:            "Move a payment to the right member",
	MoveHelp:            "For a payment recorded on the wrong member: it moves to the member you pick, and what it paid for here is unpaid again. The bank account is not touched.",
	MoveTo:              "Whose payment is it?",
	TaskCancelInvoice:   "Cancel the invoice",
	CancelInvoiceHelp:   "What is still open on it is cancelled: it should never have been charged.",
	TaskWriteOffInvoice: "Write off the invoice",
	WriteOffInvoiceHelp: "They won't pay it, and the lab stops asking. Only what is still open is written off.",
	TaskCharge:          "Extra charge",
	ChargeHelp:          "Adds to what they owe: a course, a locker, a lost key. It is paid like any fee.",
	WhatFor:             "What for",
	ChargePlaceholder:   "Arduino course",
	TaskOther:           "Other entry",
	TaskMatch:           "Match a payment",
	MatchHelp:           "Payments from the bank that could not be placed wait here. Pick the one that is this member's.",
	NoUnmatched:         "There are no unmatched payments.",
	BankMessage:         "Message",
	ItIsTheirs:          "It is this member's",
	Total:               "Total",
	ReceivedOn:          "Received on",
	How:                 "How",
	WhatItPays:          "What it pays",
	PaymentHelp:         "It pays the oldest unpaid fees first. Anything more than they owe stays as credit for the coming fees.",

	PickFees:       "Pick at least one fee first.",
	PickPayment:    "Pick the payment first.",
	PickMember:     "Pick the member it belongs to.",
	NothingOwedOn:  "Nothing is owed on them.",
	NothingLeft:    "Nothing is left of it.",
	MoreThanLeft:   func(amount string) string { return "That is more than is left of it (" + amount + ")." },
	NotThisWay:     "That line can't be changed this way.",
	AlreadyMatched: "That payment has already been matched.",
}
