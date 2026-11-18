package i18n

// The words of the Import page that take more than a line each: what is wrong
// with a file, or worth a look, in each language.

import (
	"fmt"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/money"
)

// monthNames are each language's month names. Set in init, because the
// messages refer to the functions here: a direct reference would be an
// initialisation cycle.
var monthNames = map[Lang]*[12]string{}

func init() {
	monthNames[Finnish], monthNames[English] = &fi.Months, &en.Months
}

// months lists periods by name, the first six and then an ellipsis.
func months(l Lang, ps []date.Period) string {
	names := make([]string, 0, min(len(ps), 6))
	for i, p := range ps {
		if i == 6 {
			names = append(names, "…")
			break
		}
		t := p.Time()
		names = append(names, monthNames[l][t.Month()-time.January]+" "+t.Format("2006"))
	}
	return strings.Join(names, ", ")
}

// plural picks the singular or the plural form for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func fiDate(d date.Date) string { return d.Time().Format("2.1.2006") }

func plainMoney(c money.Cents, l Lang) string {
	s := c.String()
	if l == Finnish {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + " €"
}

func importIssueFI(i registry.Issue) string {
	switch i.Code {
	case registry.NotUTF8:
		return "Tiedosto ei ole UTF-8-tekstiä."
	case registry.NoSeparator:
		return "Tiedostosta puuttuu tilitapahtumia edeltävä rivi --."
	case registry.BadJoinDate:
		return "Liittymispäivä ei ole päivämäärä: " + i.Text
	case registry.BadFee:
		return "Jäsenmaksua ei voi lukea: " + i.Text
	case registry.BadID:
		return "Jäsennumeroa ei voi lukea: " + i.Text
	case registry.BadLedgerLine:
		return "Tilitapahtumaa ei voi lukea: " + i.Text
	case registry.NotWholeEuros:
		return "Summa ei ole kokonaisia euroja: " + i.Text
	case registry.ZeroAmount:
		return "Tapahtuman summa on nolla: " + i.Text
	case registry.NoName:
		return "Etu- tai sukunimi tarvitaan."
	case registry.NoID:
		return "Tiedostossa ei ole jäsennumeroa (id)."
	case registry.NoJoinDate:
		return "Tiedostossa ei ole liittymispäivää (date)."
	case registry.NoFee:
		return "Tiedostossa ei ole jäsenmaksua (fee)."
	case registry.IDTaken:
		return fmt.Sprintf("Jäsennumero %d on jo toisella jäsenellä, jota ei ole tuotu rekisteristä.", i.Member)
	case registry.DifferentVersion:
		return fmt.Sprintf("Jäsen %d on tuotu tämän tiedoston eri versiosta. Tuonti vain luo, se ei korvaa.", i.Member)
	case registry.ReferenceTaken:
		return fmt.Sprintf("Viite %s on jo jäsenellä %d.", i.Text, i.Member)
	case registry.OldReferenceTaken:
		return fmt.Sprintf("Vanha viite %s on jo jäsenellä %d.", i.Text, i.Member)
	case registry.TwoCharges:
		return "Kaksi maksua samalle kuukaudelle: " + months(Finnish, []date.Period{i.Date}) + "."
	case registry.KeyTaken:
		return fmt.Sprintf("SSH-avain on jo jäsenellä %d.", i.Member)
	case registry.BadEndMonth:
		return "Päättymiskuukausi ei ole kuukausi: " + i.Text
	case registry.EndBeforeJoin:
		return "Jäsenyys päättyisi ennen liittymistä."
	case registry.SameIDInBatch:
		return "Sama jäsennumero kuin tiedostolla " + i.Text + " tässä erässä."
	case registry.SameRefInBatch:
		return "Sama viite kuin tiedostolla " + i.Text + " tässä erässä."
	case registry.SameKeyInBatch:
		return "Sama SSH-avain kuin tiedostolla " + i.Text + " tässä erässä."
	case registry.NoRefLine:
		return "Tiedostossa ei ole viitettä; viitteeksi tulee " + i.Text + "."
	case registry.OnlyOneName:
		return "Vain yksi nimi. Tarkista nimen jako."
	case registry.UnknownLanguage:
		return "Tuntematon kieli " + i.Text + "; käytetään labin oletuskieltä."
	case registry.SeveralFees:
		return fmt.Sprintf("Tiedostossa on %d jäsenmaksua; vain nykyinen (%s) tuodaan.", i.N, plainMoney(i.Amount, Finnish))
	case registry.Adjustments:
		return fmt.Sprintf("%d %s muuna kuin kuun 1. päivänä; tuodaan oikaisuina.", i.N, plural(i.N, "veloitus", "veloitusta"))
	case registry.NotAKey:
		return "keyID-rivi ei ole SSH-avain, jätetään pois: " + i.Text
	case registry.UnknownLines:
		return "Tuntemattomat rivit jätetään pois: " + i.Text
	case registry.SkippedMonths:
		return fmt.Sprintf("Rekisteri ei veloittanut %d kuukautta (%s); niitä ei veloiteta.", len(i.Months), months(Finnish, i.Months))
	case registry.TrailingCharges:
		return fmt.Sprintf("Seuraava veloitusajo veloittaa %d %s (%s), yhteensä %s.", len(i.Months), plural(len(i.Months), "kuukauden", "kuukautta"), months(Finnish, i.Months), plainMoney(i.Amount, Finnish))
	case registry.ChargedAfterEnd:
		return "Rekisteri veloitti päättymisen jälkeen (viimeksi " + months(Finnish, []date.Period{i.Date}) + ")."
	case finance.RegistryPaidOnOrAfterStart:
		return fiFinance.RegistryPaidAfter(dmy(string(i.Date)))
	case registry.DoorByHand:
		return fmt.Sprintf("SSH-avaimet (%d) tallennetaan ilman oven avausoikeutta, koska maksu ei sisällä sitä. Hallitus antaa sen käsin, jos kuuluu.", i.N)
	case registry.DoorGranted:
		if i.Until != nil {
			return fmt.Sprintf("Maksu sisältää kulkuoikeuden: oven avausoikeus %s–%s, päättyy jäsenyyden mukana. Palaavalle hallitus antaa sen uudelleen.", fiDate(i.Date), fiDate(*i.Until))
		}
		return fmt.Sprintf("Maksu sisältää kulkuoikeuden: oven avausoikeus %s alkaen.", fiDate(i.Date))
	case registry.OddFee:
		return fmt.Sprintf("Maksu %s ei ole 5, 10, 15 eikä 20 €. Oven avausoikeutta ei anneta; hallitus päättää siitä.", plainMoney(i.Amount, Finnish))
	case registry.FeeChangesLater:
		return fmt.Sprintf("Maksu muuttuu %s summaan %s, joten sen luokka on epäselvä. Oven avausoikeutta ei anneta; hallitus päättää siitä.", fiDate(i.Date), plainMoney(i.Amount, Finnish))
	}
	return string(i.Code)
}

func importIssueEN(i registry.Issue) string {
	switch i.Code {
	case registry.NotUTF8:
		return "The file is not UTF-8 text."
	case registry.NoSeparator:
		return "The file has no -- line before its ledger."
	case registry.BadJoinDate:
		return "The join date is not a date: " + i.Text
	case registry.BadFee:
		return "The fee cannot be read: " + i.Text
	case registry.BadID:
		return "The id cannot be read: " + i.Text
	case registry.BadLedgerLine:
		return "A ledger line cannot be read: " + i.Text
	case registry.NotWholeEuros:
		return "An amount is not whole euros: " + i.Text
	case registry.ZeroAmount:
		return "A ledger line is zero: " + i.Text
	case registry.NoName:
		return "A first or a last name is required."
	case registry.NoID:
		return "The file has no id."
	case registry.NoJoinDate:
		return "The file has no join date."
	case registry.NoFee:
		return "The file has no fee."
	case registry.IDTaken:
		return fmt.Sprintf("Id %d belongs to a member who was not imported from the registry.", i.Member)
	case registry.DifferentVersion:
		return fmt.Sprintf("Member %d was imported from a different version of this file. Importing only creates; it never overwrites.", i.Member)
	case registry.ReferenceTaken:
		return fmt.Sprintf("Reference %s already belongs to member %d.", i.Text, i.Member)
	case registry.OldReferenceTaken:
		return fmt.Sprintf("Old reference %s already belongs to member %d.", i.Text, i.Member)
	case registry.TwoCharges:
		return "Two charges for " + months(English, []date.Period{i.Date}) + "."
	case registry.KeyTaken:
		return fmt.Sprintf("The SSH key already belongs to member %d.", i.Member)
	case registry.BadEndMonth:
		return "The end month is not a month: " + i.Text
	case registry.EndBeforeJoin:
		return "Membership would end before it started."
	case registry.SameIDInBatch:
		return "Same id as " + i.Text + " in this batch."
	case registry.SameRefInBatch:
		return "Same reference as " + i.Text + " in this batch."
	case registry.SameKeyInBatch:
		return "Same SSH key as " + i.Text + " in this batch."
	case registry.NoRefLine:
		return "The file has no reference; it will be " + i.Text + "."
	case registry.OnlyOneName:
		return "Only one name. Check how it is split."
	case registry.UnknownLanguage:
		return "Unknown language " + i.Text + "; the lab's default is used."
	case registry.SeveralFees:
		return fmt.Sprintf("The file lists %d fees; only the current one (%s) is imported.", i.N, plainMoney(i.Amount, English))
	case registry.Adjustments:
		return fmt.Sprintf("%d negative %s off the 1st of a month, kept as %s.", i.N, plural(i.N, "entry", "entries"), plural(i.N, "an adjustment", "adjustments"))
	case registry.NotAKey:
		return "A keyID line is not an SSH public key and is left out: " + i.Text
	case registry.UnknownLines:
		return "Unrecognised lines left out: " + i.Text
	case registry.SkippedMonths:
		return fmt.Sprintf("The registry never charged %d %s (%s); %s uncharged.", len(i.Months), plural(len(i.Months), "month", "months"), months(English, i.Months), plural(len(i.Months), "it stays", "they stay"))
	case registry.TrailingCharges:
		return fmt.Sprintf("The next accrual run will charge %d %s (%s), %s in all.", len(i.Months), plural(len(i.Months), "month", "months"), months(English, i.Months), plainMoney(i.Amount, English))
	case registry.ChargedAfterEnd:
		return "The registry charged after the end month (last " + months(English, []date.Period{i.Date}) + ")."
	case finance.RegistryPaidOnOrAfterStart:
		return enFinance.RegistryPaidAfter(dmy(string(i.Date)))
	case registry.DoorByHand:
		return fmt.Sprintf("%d SSH %s kept without door access, as the fee does not pay for it. The board grants it by hand where it is due.", i.N, plural(i.N, "key is", "keys are"))
	case registry.DoorGranted:
		if i.Until != nil {
			return fmt.Sprintf("The fee includes door access: door.unlock from %s, revoked on %s with the membership. The board grants it again to someone who returns.", i.Date, *i.Until)
		}
		return fmt.Sprintf("The fee includes door access: door.unlock from %s.", i.Date)
	case registry.OddFee:
		return fmt.Sprintf("The fee %s is not 5, 10, 15 or 20 €. No door access is granted; the board decides.", plainMoney(i.Amount, English))
	case registry.FeeChangesLater:
		return fmt.Sprintf("The fee changes to %s on %s, so what it pays for is unclear. No door access is granted; the board decides.", plainMoney(i.Amount, English), i.Date)
	}
	return string(i.Code)
}

func importReasonFI(r importer.Reason) string {
	switch r {
	case importer.TooLarge:
		return "Liian suuri tuotavaksi tiedostoksi."
	case importer.NotText:
		return "Ei tekstitiedosto eikä mikään tunnettu tiedostolaji."
	case importer.Empty:
		return "Tyhjä tiedosto."
	}
	return "Ei jäsentiedosto eikä mikään muu tunnettu tiedostolaji."
}

func importReasonEN(r importer.Reason) string {
	switch r {
	case importer.TooLarge:
		return "Too large for any file this page takes."
	case importer.NotText:
		return "Not a text file, nor any kind this page takes."
	case importer.Empty:
		return "The file is empty."
	}
	return "Not a member file, nor any other kind this page takes."
}

func importKindFI(kind string) string {
	switch kind {
	case registry.Kind:
		return "Jäsentiedostot hacklab-jasenrekisteristä (members/…), yksi kustakin jäsenestä"
	case holvi.Kind:
		return fiFinance.KindJournal
	case epassi.Kind:
		return fiFinance.KindEpassi
	}
	return kind
}

func importKindEN(kind string) string {
	switch kind {
	case registry.Kind:
		return "Member files from hacklab-jasenrekisteri (members/…), one per member"
	case holvi.Kind:
		return enFinance.KindJournal
	case epassi.Kind:
		return enFinance.KindEpassi
	}
	return kind
}
