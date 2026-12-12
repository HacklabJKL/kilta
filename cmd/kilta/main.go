// Command kilta runs the membership register and its administration tasks.
//
//	kilta serve                         run the web server
//	kilta lab add SLUG NAME HOST…       add a lab and the hostnames it answers on
//	kilta lab signin SLUG ISSUER CLIENT set how a lab's people sign in
//	kilta lab directory SLUG CLIENT     set how a lab's accounts are managed
//	kilta lab list                      list labs and their hostnames
//	kilta lab door-roles SLUG ROLES     set which provider roles may check door access
//	kilta link SLUG MEMBER SUBJECT      link a sign-in to a member
//	kilta grant SLUG MEMBER ROLE        give a member a role here
//	kilta seed SLUG                     fill a lab with obviously fake demo members
//	kilta accrue [-dry] SLUG            post missing subscription charges
//
// Every command reads and writes the databases in the directory given by
// KILTA_DATA (default ./data). The server signs session cookies with
// KILTA_SESSION_SECRET, at least 32 random characters.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // time zones even in a container without them

	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/money"
	"github.com/HacklabJKL/kilta/internal/reference"
	"github.com/HacklabJKL/kilta/internal/server"
)

const usage = `usage:
  kilta serve [-addr :8080] [-dev-open] [-accrue]
  kilta lab add [-lang fi] [-tz Europe/Helsinki] SLUG NAME HOST...
  kilta lab signin [-scopes ...] [-board-roles board] [-api-clients ...] SLUG ISSUER CLIENT_ID
  kilta lab directory [-member-groups /members] [-board-groups /board] [-admin-roles ...] [-invite-lifespan 168h] SLUG CLIENT_ID
  kilta lab directory -off SLUG
  kilta lab list
  kilta lab door-roles SLUG "ROLE ..."
  kilta link SLUG MEMBER_ID SUBJECT
  kilta grant SLUG MEMBER_ID ROLE
  kilta seed SLUG
  kilta accrue [-dry] [-upto YYYY-MM-DD] SLUG`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kilta:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	dataDir := os.Getenv("KILTA_DATA")
	if dataDir == "" {
		dataDir = "data"
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	labs, err := lab.Open(ctx, dataDir)
	if err != nil {
		return err
	}
	defer labs.Close()

	switch {
	case args[0] == "serve":
		return serve(ctx, labs, args[1:])
	case len(args) >= 2 && args[0] == "lab" && args[1] == "add":
		return addLab(ctx, labs, args[2:])
	case len(args) >= 2 && args[0] == "lab" && args[1] == "signin":
		return setSignIn(ctx, labs, args[2:])
	case len(args) >= 2 && args[0] == "lab" && args[1] == "directory":
		return setDirectory(ctx, labs, args[2:])
	case len(args) >= 2 && args[0] == "lab" && args[1] == "list":
		return listLabs(ctx, labs)
	case len(args) >= 2 && args[0] == "lab" && args[1] == "door-roles":
		return setDoorRoles(ctx, labs, args[2:])
	case args[0] == "link":
		return link(ctx, labs, args[1:])
	case args[0] == "grant":
		return grant(ctx, labs, args[1:])
	case len(args) == 2 && args[0] == "seed":
		return seed(ctx, labs, args[1])
	case args[0] == "accrue":
		return accrue(ctx, labs, args[1:])
	}
	return errors.New(usage)
}

func serve(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "address to listen on")
	devOpen := fs.Bool("dev-open", false, "treat every request as the board (local development only)")
	accrueDaily := fs.Bool("accrue", false, "post missing subscription charges at start and then daily, for every lab")
	fs.Parse(args)

	secret, err := sessionSecret(*devOpen)
	if err != nil {
		return err
	}
	if *devOpen {
		slog.Warn("running with -dev-open: everyone is treated as the board")
	}
	a := &auth.Auth{Secret: secret, Providers: auth.NewProviders(nil)}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(labs, server.Options{Auth: a, DevOpen: *devOpen}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	if *accrueDaily {
		go accrueEveryDay(ctx, labs)
	}
	slog.Info("listening", "addr", *addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

// sessionSecret is the key session cookies are signed with. Without one the
// server will not start, except with -dev-open, where a random key is made
// and everyone is signed out on every restart.
func sessionSecret(devOpen bool) ([]byte, error) {
	s := os.Getenv("KILTA_SESSION_SECRET")
	if len(s) >= 32 {
		return []byte(s), nil
	}
	if s != "" {
		return nil, errors.New("KILTA_SESSION_SECRET must be at least 32 characters")
	}
	if !devOpen {
		return nil, errors.New("set KILTA_SESSION_SECRET to at least 32 random characters, for example from: openssl rand -hex 32")
	}
	b := make([]byte, 32)
	rand.Read(b)
	return b, nil
}

func addLab(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("lab add", flag.ExitOnError)
	lang := fs.String("lang", "fi", "default language: fi or en")
	tz := fs.String("tz", "Europe/Helsinki", "the lab's time zone")
	fs.Parse(args)
	if fs.NArg() < 3 {
		return errors.New("usage: kilta lab add [-lang fi] [-tz Europe/Helsinki] SLUG NAME HOST...")
	}
	l, err := labs.Create(ctx, lab.New{
		Slug: fs.Arg(0), Name: fs.Arg(1), Language: *lang, TimeZone: *tz, Hosts: fs.Args()[2:],
	})
	if err != nil {
		return err
	}
	fmt.Printf("added %s (%s, %s)\n", l.Slug, l.Name, l.TimeZone)
	return nil
}

func listLabs(ctx context.Context, labs *lab.Registry) error {
	rows, err := labs.Control().ListLabs(ctx)
	if err != nil {
		return err
	}
	for _, l := range rows {
		hosts, err := labs.Control().HostsOfLab(ctx, l.ID)
		if err != nil {
			return err
		}
		signin := "no sign-in"
		if _, ok := auth.ConfigOf(l); ok {
			signin = l.OidcIssuer.String
		}
		fmt.Printf("%-16s %-30s %-18s %v  %s\n", l.Slug, l.Name, l.TimeZone, hosts, signin)
	}
	return nil
}

// seed adds obviously fake members with a year of history, for trying the
// pages out. It refuses to touch a lab that already has members.
func seed(ctx context.Context, labs *lab.Registry, slug string) error {
	l, err := labs.BySlug(ctx, slug)
	if err != nil {
		return err
	}
	existing, err := l.Q.ListMembers(ctx)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return fmt.Errorf("%s already has %d members; not seeding", slug, len(existing))
	}

	today := l.Today()
	thisMonth := date.PeriodOf(today)
	since := date.MonthsAfter(thisMonth, -24)
	half := money.Euros(10)
	// Hacklab Jyväskylä's way: a monthly membership from the 1st after
	// joining, at a reduced price for students; and another lab's: a yearly
	// association fee with monthly access. Plus lockers.
	plans := map[string]int64{}
	for _, p := range []labdb.NewPlan{
		{Name: "Jäsenmaksu", Price: money.Euros(20), ReducedPrice: &half, ExclusiveGroup: "Jäsenyys", Capabilities: []string{"door.unlock"}},
		{Name: "Kannatusjäsenyys", Price: money.Euros(40), ExclusiveGroup: "Jäsenyys", Capabilities: []string{"door.unlock"}},
		{Name: "Yhdistyksen jäsenmaksu", Price: money.Euros(20), EveryMonths: 12},
		{Name: "Kulkuoikeus", Price: money.Euros(25), Capabilities: []string{"door.unlock"}},
		// Billed on invoices of its own, each with its own reference.
		{Name: "Kaappi", Price: money.Euros(15), EveryMonths: 3, Invoiced: true},
	} {
		p.PriceFrom = since
		id, err := labdb.CreatePlan(ctx, l.DB, p, "seed")
		if err != nil {
			return err
		}
		plans[p.Name] = id
	}
	monthly := func(plan string) func(date.Date) []labdb.NewSubscription {
		return func(j date.Date) []labdb.NewSubscription {
			return []labdb.NewSubscription{{PlanID: plans[plan], StartsOn: date.NextPeriod(j)}}
		}
	}
	people := []struct {
		first, last, nick string
		monthsAgo         int // joined this many months ago; -1 for an applicant
		plans             func(joined date.Date) []labdb.NewSubscription
		reduced           bool  // a student, on the reduced rate
		paid              int64 // euros paid in total
	}{
		{"Testi", "Testaaja", "testi", 14, monthly("Jäsenmaksu"), false, 280},
		{"Maija", "Mallikas", "", 9, monthly("Kannatusjäsenyys"), false, 240},
		{"Erkki", "Esimerkki", "erkki", 7, monthly("Jäsenmaksu"), true, 70},
		{"Liisa", "Lorem", "", 5, func(j date.Date) []labdb.NewSubscription {
			return []labdb.NewSubscription{
				{PlanID: plans["Yhdistyksen jäsenmaksu"], StartsOn: j},
				{PlanID: plans["Kulkuoikeus"], StartsOn: date.NextPeriod(j)},
				{PlanID: plans["Kaappi"], StartsOn: date.NextPeriod(j), Note: "kaappi 12"},
			}
		}, false, 100},
		{"", "Ipsum", "", -1, nil, false, 0},
	}
	for i, p := range people {
		m := labdb.NewMember{FirstNames: p.first, LastName: p.last, Nick: p.nick}
		if p.monthsAgo >= 0 {
			joined := date.MonthsAfter(today, -p.monthsAgo)
			m.JoinedOn = &joined
			m.Subscriptions = p.plans(joined)
		}
		id, err := labdb.AddMember(ctx, l.DB, m)
		if err != nil {
			return err
		}
		if p.reduced {
			if _, err := labdb.SetReducedRate(ctx, labdb.New(l.DB), id, *m.JoinedOn, nil, "opiskelija"); err != nil {
				return err
			}
		}
		if _, err := labdb.Accrue(ctx, l.DB, id, today, "seed"); err != nil {
			return err
		}
		if p.paid > 0 {
			// Paid with the member's own reference, as a bank import would.
			if _, err := labdb.RecordPayment(ctx, l.DB, labdb.Payment{
				Date:         date.AddMonths(thisMonth, -1),
				Amount:       money.Euros(p.paid),
				Source:       "seed",
				SourceID:     fmt.Sprintf("payment-%d", i),
				Reference:    reference.ForMember(id),
				Counterparty: strings.ToUpper(p.last + " " + p.first),
				Description:  "Bank transfer",
				CreatedBy:    "seed",
			}); err != nil {
				return err
			}
		}
		fmt.Printf("member %d: %s %s\n", id, p.last, p.first)
	}

	// A course invoiced on its own, unpaid; and money nobody can match.
	if _, err := labdb.CreateInvoice(ctx, l.DB, labdb.NewInvoice{
		MemberID: 3, IssuedOn: today, DueOn: date.DaysAfter(today, labdb.DefaultDueDays), OwnReference: true,
		Items:     []labdb.InvoiceItem{{Description: "Arduino-kurssi", Amount: money.Euros(30)}},
		CreatedBy: "seed",
	}); err != nil {
		return err
	}
	_, err = labdb.RecordPayment(ctx, l.DB, labdb.Payment{
		Date: date.AddMonths(thisMonth, -1), Amount: money.Euros(20), Source: "seed", SourceID: "unmatched",
		Reference: "12345", Counterparty: "JOKU MUU", Message: "jäsenmaksu", Description: "Bank transfer", CreatedBy: "seed",
	})
	return err
}
