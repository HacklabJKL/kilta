package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/i18n"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/membership"
)

const importUsage = "usage: kilta import [-dry] [-status active|paused|unpaid|former|applicant] SLUG FILE|DIR..."

// importFiles is the Import page on the command line: it prints the same
// review, then imports every file that can be, each member in a transaction
// of its own. With -dry it only prints the review.
func importFiles(ctx context.Context, labs *lab.Registry, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	dry := fs.Bool("dry", false, "only print the review; import nothing")
	statusFlag := fs.String("status", "active", "the status member files are imported with")
	// Flags may come after the lab and the files too.
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-dry" || a == "--dry" || strings.HasPrefix(a, "-status=") || strings.HasPrefix(a, "--status="):
			flags = append(flags, a)
		case (a == "-status" || a == "--status") && i+1 < len(args):
			flags = append(flags, a, args[i+1])
			i++
		default:
			rest = append(rest, a)
		}
	}
	if err := fs.Parse(flags); err != nil {
		return errors.New(importUsage)
	}
	status := membership.Status(*statusFlag)
	if !slices.Contains(registry.Statuses, status) {
		return fmt.Errorf("unknown status %q\n%s", *statusFlag, importUsage)
	}
	if len(rest) < 2 {
		return errors.New(importUsage)
	}
	l, err := labs.BySlug(ctx, rest[0])
	if err != nil {
		return err
	}
	files, err := readImportFiles(rest[1:])
	if err != nil {
		return err
	}

	m := i18n.For(i18n.English)
	today := l.Today()
	review, err := importer.Plan(ctx, l.Q, files, status, today)
	if err != nil {
		return err
	}
	counts := map[registry.Tier]int{}
	door, keysOnly := 0, 0
	classes := map[registry.FeeClass]int{}
	for _, p := range review.Members {
		counts[p.Tier()]++
		if p.Importable() {
			classes[p.FeeClass]++
			if p.Door {
				door++
			} else if len(p.Keys) > 0 {
				keysOnly++
			}
		}
		printPlan(os.Stdout, m, p)
	}
	if review.Bank() {
		fmt.Printf("%d bank and Epassi files: import those on the Import page.\n", len(review.Journals)+len(review.Epassi))
	}
	if len(review.Unknown) > 0 {
		fmt.Println("Not recognised:")
		for _, u := range review.Unknown {
			fmt.Printf("  %s: %s\n", u.Name, m.ImportReason(u.Reason))
		}
	}
	fmt.Printf("\n%d ready, %d to check, %d cannot be imported, %d already imported, %d not recognised.\n",
		counts[registry.Ready], counts[registry.Check], counts[registry.Blocked], counts[registry.Done], len(review.Unknown))
	if len(classes) > 0 {
		fmt.Print("Fees of the members to import:")
		for _, c := range []registry.FeeClass{registry.BasicDiscounted, registry.BasicRegular, registry.DoorDiscounted, registry.DoorRegular, registry.Unclassified} {
			if classes[c] > 0 {
				fmt.Printf(" %d %s;", classes[c], m.ImportFeeClass(c))
			}
		}
		fmt.Println()
	}
	if door+keysOnly > 0 {
		fmt.Println(m.ImportDoorSummary(door, keysOnly))
	}
	if *dry {
		return nil
	}

	lm := i18n.For(i18n.Lang(l.DefaultLanguage))
	words := registry.Words{Fee: lm.ImportFeeName, Door: lm.ImportDoorFeeName, Payment: lm.ImportPaymentWord, Adjustment: lm.ImportAdjustmentWord}
	actor := "kilta import"
	if u := os.Getenv("USER"); u != "" {
		actor += " (" + u + ")"
	}
	imported, failed, importedDoor, importedKeysOnly := 0, 0, 0, 0
	for _, p := range review.Members {
		if !p.Importable() {
			continue
		}
		// Planned again, so a file that clashes with one imported a moment
		// ago in this same run is refused rather than half written.
		again, err := importer.PlanMember(ctx, l.Q, p.FileName, p.Data, p.Status, today, registry.Overrides{})
		if err != nil {
			return err
		}
		if !again.Importable() {
			failed++
			fmt.Printf("%s: not imported: %s\n", p.FileName, issues(m, again.Blockers))
			continue
		}
		out, err := registry.Apply(ctx, l.DB, again, actor, today, words)
		if err != nil {
			failed++
			fmt.Printf("%s: not imported: %v\n", p.FileName, err)
			continue
		}
		imported++
		if out.Door {
			importedDoor++
		} else if out.Keys > 0 {
			importedKeysOnly++
		}
		fmt.Printf("%s: imported as member %d, %d ledger entries, balance %s\n", p.FileName, out.MemberID, out.Entries, out.Balance)
	}
	fmt.Printf("\nImported %d, failed %d.\n", imported, failed)
	if importedDoor+importedKeysOnly > 0 {
		fmt.Println(m.ImportDoorSummary(importedDoor, importedKeysOnly))
	}
	if failed > 0 {
		return fmt.Errorf("%d files failed to import", failed)
	}
	return nil
}

// readImportFiles reads the files named, and the files in the directories
// named (not their subdirectories), skipping hidden ones.
func readImportFiles(paths []string) ([]importer.File, error) {
	var files []importer.File
	add := func(path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, int64(importer.MaxBytes())+1))
		if err != nil {
			return err
		}
		files = append(files, importer.File{Name: filepath.Base(path), Data: data})
		return nil
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if err := add(path); err != nil {
				return nil, err
			}
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
				if err := add(filepath.Join(path, e.Name())); err != nil {
					return nil, err
				}
			}
		}
	}
	return files, nil
}

func printPlan(w io.Writer, m *i18n.Messages, p *registry.Plan) {
	tier := map[registry.Tier]string{
		registry.Blocked: m.ImportBlocked, registry.Check: m.ImportToCheck,
		registry.Ready: m.ImportReady, registry.Done: m.ImportAlready,
	}[p.Tier()]
	fmt.Fprintf(w, "%s  [%s]", p.FileName, tier)
	if p.ID != 0 {
		fmt.Fprintf(w, "  #%d %s", p.ID, p.Reference)
		if p.OldReference != "" {
			fmt.Fprintf(w, " (old %s)", p.OldReference)
		}
	}
	fmt.Fprintf(w, "  %s, %s, balance %s", strings.TrimSpace(p.FirstNames+" "+p.LastName), p.Status, p.Balance)
	if p.EndMonth != "" {
		fmt.Fprintf(w, ", ended %s", string(p.EndMonth)[:7])
	}
	if p.HasFee {
		parts := make([]string, len(p.FeeCharges))
		for i, c := range p.FeeCharges {
			parts[i] = c.Amount.String()
		}
		fmt.Fprintf(w, ", fee %s from %s (%s)", strings.Join(parts, " + "), string(p.FeeFrom)[:7], m.ImportFeeClass(p.FeeClass))
	}
	if p.Door {
		fmt.Fprintf(w, ", door access from %s", p.DoorFrom)
		if p.DoorUntil != nil {
			fmt.Fprintf(w, " until %s", *p.DoorUntil)
		}
	} else {
		fmt.Fprint(w, ", no door access")
	}
	fmt.Fprintln(w)
	for _, set := range []struct {
		mark   string
		issues []registry.Issue
	}{{"!", p.Blockers}, {"?", p.Warnings}, {"·", p.Notes}} {
		for _, i := range set.issues {
			fmt.Fprintf(w, "  %s %s\n", set.mark, m.ImportIssue(i))
		}
	}
}

func issues(m *i18n.Messages, list []registry.Issue) string {
	out := make([]string, len(list))
	for i, is := range list {
		out[i] = m.ImportIssue(is)
	}
	return strings.Join(out, " ")
}
