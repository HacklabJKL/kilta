package i18n

// Plans: what a lab charges for again and again, and members' subscriptions
// to them. Kept apart from Messages like the finance pages';
// TestEveryLanguageHasEveryPlanMessage checks this catalog.

import (
	"context"
	"strconv"
)

// PlanMessages is the text about plans, on the plans page and a member's.
type PlanMessages struct {
	Plans         string // the navigation link, the page title and the member page's section
	PlansIntro    string
	NoPlans       string
	NewPlan       string
	AddPlanButton string
	Name          string
	Price         string
	ReducedPrice  string
	ReducedHelp   string
	Charged       string // how often, as a label
	EveryFixed    string
	Group         string
	GroupHelp     string
	CapsHelp      string
	IncomeAccount string
	Invoiced      string
	Archived      string
	ArchivedHelp  string
	Edit          string
	ChangePrice   string
	PriceFrom     string
	PriceHelp     string
	Prices        string
	RemovePrice   string
	Subscribers   func(n int64) string
	ReducedShort  func(amount string) string
	InGroup       func(group string) string
	Grants        func(caps string) string

	// On a member's page
	Plan            string
	NoSubscriptions string
	StartsOn        string
	Until           string
	Switch          string
	End             string
	AddPlan         string
	SwitchPlan      string
	EndPlan         string
	ReducedRate     string
	EndReducedRate  string
	Reason          string
	ReasonExample   string
	LastDay         string
	SubscribeHelp   string
	SwitchHelp      string
	EndHelp         string
	ReducedRateHelp string
	ReducedMark     string // after a price the member pays reduced
	NoPlansToPick   string
	NoPlan          string
	ToPlan          string
	OnReducedRate   func(reason, span string) string
	WithPlan        func(plan string) string // a capability that comes with a plan
	Since           func(day string) string  // an open-ended span
	NothingPicked   string
}

var planCatalog = map[Lang]*PlanMessages{Finnish: &fiPlans, English: &enPlans}

// P is the plan messages for the request's language.
func P(ctx context.Context) *PlanMessages { return PlansFor(FromContext(ctx)) }

// PlansFor returns the plan messages in a language, Finnish if it is not one
// we have.
func PlansFor(l Lang) *PlanMessages {
	if m, ok := planCatalog[l]; ok {
		return m
	}
	return &fiPlans
}

var fiPlans = PlanMessages{
	Plans:         "Maksulajit",
	PlansIntro:    "Maksulaji on se, mistä jäseniltä veloitetaan säännöllisesti: jäsenmaksu, kannatusjäsenyys, kaappi. Hinta ja oikeudet määritellään tässä kerran, ja jäsenen maksu ja oven avaus seuraavat hänen maksulajejaan.",
	NoPlans:       "Maksulajeja ei ole vielä. Lisää ensimmäinen, niin jäseniä voi liittää siihen.",
	NewPlan:       "Uusi maksulaji",
	AddPlanButton: "Lisää maksulaji",
	Name:          "Nimi",
	Price:         "Hinta",
	ReducedPrice:  "Alennettu hinta",
	ReducedHelp:   "Alennetulla maksulla oleville, esimerkiksi opiskelijoille. Jätä tyhjäksi, jos he maksavat täyden hinnan.",
	Charged:       "Veloitetaan",
	EveryFixed:    "Veloitusväliä ei voi muuttaa jälkikäteen.",
	Group:         "Ryhmä",
	GroupHelp:     "Saman ryhmän maksulajeista jäsenellä voi olla vain yksi kerrallaan, esimerkiksi jäsenyys tai kannatusjäsenyys. Jätä tyhjäksi kaapeille ja muille, joita voi olla useita.",
	CapsHelp:      "Pilkuilla erotettuina, esimerkiksi door.unlock. Jäsenellä on ne niin kauan kuin hänellä on tämä maksulaji.",
	IncomeAccount: "Tulotili",
	Invoiced:      "Jokaisesta jaksosta oma lasku",
	Archived:      "Arkistoitu",
	ArchivedHelp:  "Uusia jäseniä ei voi liittää. Nykyiset jatkavat.",
	Edit:          "Muokkaa",
	ChangePrice:   "Muuta hintaa",
	PriceFrom:     "Alkaen",
	PriceHelp:     "Uusi hinta koskee kaikkia tämän maksulajin jäseniä niistä veloituksista alkaen, jotka osuvat tälle päivälle tai sen jälkeen. Jo veloitetut pysyvät ennallaan.",
	Prices:        "Hinnat",
	RemovePrice:   "Poista",
	Subscribers: func(n int64) string {
		if n == 1 {
			return "1 jäsen"
		}
		return strconv.FormatInt(n, 10) + " jäsentä"
	},
	ReducedShort: func(a string) string { return "alennettu " + a },
	InGroup:      func(g string) string { return "ryhmä " + g },
	Grants:       func(c string) string { return "oikeudet: " + c },

	Plan:            "Maksulaji",
	NoSubscriptions: "Ei maksulajeja: jäseneltä ei veloiteta mitään.",
	StartsOn:        "Alkaa",
	Until:           "Päättyy",
	Switch:          "Vaihda",
	End:             "Lopeta",
	AddPlan:         "Lisää maksulaji",
	SwitchPlan:      "Vaihda maksulaji",
	EndPlan:         "Lopeta maksulaji",
	ReducedRate:     "Alennettu maksu",
	EndReducedRate:  "Lopeta alennettu maksu",
	Reason:          "Syy",
	ReasonExample:   "opiskelija",
	LastDay:         "Viimeinen päivä",
	SubscribeHelp:   "Ensimmäinen veloitus osuu aloituspäivälle ja seuraavat aina saman kuun päivälle (enintään 28.). Jäsenellä on maksulajin oikeudet aloituspäivästä alkaen.",
	SwitchHelp:      "Jo veloitetut maksut pysyvät. Vanha maksulaji päättyy ja uusi alkaa ensimmäisenä veloittamattomana maksupäivänä tästä päivästä alkaen, joten jäseneltä veloitetaan kerran jaksossa eikä ovi mene välillä kiinni.",
	EndHelp:         "Viimeisen päivän jälkeen ei veloiteta, ja maksulajin oikeudet päättyvät. Oletuksena on viimeinen päivä, josta on jo veloitettu.",
	ReducedRateHelp: "Alennetulla maksulla jäsen maksaa maksulajien alennetun hinnan niistä veloituksista, jotka osuvat tälle ajalle. Kun se päättyy, täysi hinta palaa itsestään.",
	ReducedMark:     "alennettu",
	NoPlansToPick:   "Lisää ensin maksulaji Maksulajit-sivulla.",
	NoPlan:          "Ei maksulajia",
	ToPlan:          "Uusi maksulaji",
	OnReducedRate: func(reason, span string) string {
		if reason == "" {
			return "Alennettu maksu " + span
		}
		return "Alennettu maksu (" + reason + ") " + span
	},
	WithPlan:      func(p string) string { return "maksulajista " + p },
	Since:         func(d string) string { return d + " alkaen" },
	NothingPicked: "Valitse maksulaji jäsenen sivulta.",
}

var enPlans = PlanMessages{
	Plans:         "Plans",
	PlansIntro:    "A plan is what members are charged for again and again: the membership, a supporter membership, a locker. Its price and what it grants are set once here, and each member's fee and door access follow the plans they have.",
	NoPlans:       "No plans yet. Add the first, and members can be subscribed to it.",
	NewPlan:       "New plan",
	AddPlanButton: "Add plan",
	Name:          "Name",
	Price:         "Price",
	ReducedPrice:  "Reduced price",
	ReducedHelp:   "For members on a reduced rate, such as students. Leave empty if they pay the full price.",
	Charged:       "Charged",
	EveryFixed:    "How often cannot be changed later.",
	Group:         "Group",
	GroupHelp:     "A member has at most one plan of a group at a time: the membership or the supporter membership, say. Leave empty for lockers and anything else someone can have several of.",
	CapsHelp:      "Separated by commas, like door.unlock. Members hold them for as long as they have this plan.",
	IncomeAccount: "Income account",
	Invoiced:      "An invoice for each period",
	Archived:      "Archived",
	ArchivedHelp:  "No new members can be subscribed. Those who have it carry on.",
	Edit:          "Edit",
	ChangePrice:   "Change price",
	PriceFrom:     "From",
	PriceHelp:     "Everyone on this plan pays the new price for charges falling on or after this day. Charges already made stay as they were.",
	Prices:        "Prices",
	RemovePrice:   "Remove",
	Subscribers: func(n int64) string {
		if n == 1 {
			return "1 member"
		}
		return strconv.FormatInt(n, 10) + " members"
	},
	ReducedShort: func(a string) string { return "reduced " + a },
	InGroup:      func(g string) string { return "group " + g },
	Grants:       func(c string) string { return "grants " + c },

	Plan:            "Plan",
	NoSubscriptions: "No plans: the member is not charged anything.",
	StartsOn:        "Starts",
	Until:           "Ends",
	Switch:          "Switch",
	End:             "End",
	AddPlan:         "Add a plan",
	SwitchPlan:      "Switch plan",
	EndPlan:         "End a plan",
	ReducedRate:     "Reduced rate",
	EndReducedRate:  "End the reduced rate",
	Reason:          "Reason",
	ReasonExample:   "student",
	LastDay:         "Last day",
	SubscribeHelp:   "The first charge falls on the start day and the rest on the same day of the month (the 28th at most). The member holds the plan's capabilities from the start day.",
	SwitchHelp:      "Charges already made stand. The old plan ends and the new one starts on the first charge day from this day on that is not charged yet, so the member is charged once a period and their access does not lapse.",
	EndHelp:         "Nothing is charged after the last day, and the plan's capabilities end with it. By default, the last day already charged for.",
	ReducedRateHelp: "On a reduced rate the member pays plans' reduced prices for charges falling in it. When it ends, the full price comes back by itself.",
	ReducedMark:     "reduced",
	NoPlansToPick:   "Add a plan on the Plans page first.",
	NoPlan:          "No plan",
	ToPlan:          "New plan",
	OnReducedRate: func(reason, span string) string {
		if reason == "" {
			return "Reduced rate " + span
		}
		return "Reduced rate (" + reason + ") " + span
	},
	WithPlan:      func(p string) string { return "with " + p },
	Since:         func(d string) string { return "from " + d },
	NothingPicked: "Pick a plan on the member's page.",
}
