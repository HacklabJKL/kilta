package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// accrue posts a lab's missing subscription charges, like membership's
// `npm run accrue`:
//
//	kilta accrue jyvaskyla              post everything due up to today
//	kilta accrue -dry jyvaskyla         show what would be posted
//	kilta accrue -upto 2026-06-01 jyvaskyla
func accrue(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("accrue", flag.ExitOnError)
	dry := fs.Bool("dry", false, "only show what would be posted")
	upto := fs.String("upto", "", "post what falls due up to and including this day (default the lab's today)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("usage: kilta accrue [-dry] [-upto YYYY-MM-DD] SLUG")
	}
	l, err := labs.BySlug(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	upTo := l.Today()
	if *upto != "" {
		if upTo, err = date.Parse(*upto); err != nil {
			return err
		}
		if upTo > l.Today() {
			return fmt.Errorf("charges are posted when they fall due; -upto cannot be after today (%s)", l.Today())
		}
	}
	res, err := labdb.AccrueAll(ctx, l.DB, upTo, "accrual", *dry)
	if err != nil {
		return err
	}
	verb := "Posted"
	if *dry {
		verb = "Would post"
	}
	fmt.Printf("%s %d charge(s) up to %s\n", verb, res.Posted, res.UpTo)
	ctx = i18n.WithLang(ctx, i18n.Lang(l.DefaultLanguage))
	for _, m := range res.Members {
		var items []string
		for _, c := range m.Charges {
			items = append(items, fmt.Sprintf("%s %s %s", c.Name, c.Period, i18n.Money(ctx, c.Amount)))
		}
		fmt.Printf("  %d %s: %s\n", m.MemberID, m.Name, strings.Join(items, ", "))
	}
	if res.Posted == 0 {
		fmt.Println("  (nothing missing: every member is charged up to date)")
	}
	return nil
}

// accrueEveryDay posts every lab's missing charges when the server starts and
// then once a day, on each lab's own day: it looks every hour and runs for a
// lab whose day has changed since its last run. Accrual is idempotent, so a
// restart or a second server does no harm. Errors are logged and retried on
// the next tick.
func accrueEveryDay(ctx context.Context, labs *lab.Registry) {
	last := map[string]date.Date{}
	run := func() {
		rows, err := labs.Control().ListLabs(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "accrual: listing labs", "err", err)
			return
		}
		for _, row := range rows {
			l, err := labs.BySlug(ctx, row.Slug)
			if err != nil {
				slog.ErrorContext(ctx, "accrual: opening lab", "lab", row.Slug, "err", err)
				continue
			}
			today := l.Today()
			if last[l.Slug] == today {
				continue
			}
			res, err := labdb.AccrueAll(ctx, l.DB, today, "accrual", false)
			if err != nil {
				slog.ErrorContext(ctx, "accrual failed", "lab", l.Slug, "err", err)
				continue
			}
			last[l.Slug] = today
			slog.InfoContext(ctx, "accrual", "lab", l.Slug, "up_to", today, "posted", res.Posted, "members", len(res.Members))
		}
	}
	run()
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			run()
		}
	}
}
