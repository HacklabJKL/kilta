package importer

import (
	"context"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/membership"
)

// File is one file dropped on the page, with a person's corrections to it
// from an earlier review.
type File struct {
	Name      string
	Data      []byte
	Overrides registry.Overrides
}

// Unknown is a file no kind recognised.
type Unknown struct {
	Name   string
	Reason Reason
}

// Review is what a batch of files would become.
type Review struct {
	// Member files, what needs a person first, then by name.
	Members []*registry.Plan
	// Holvi journals and Epassi exports, in the order dropped.
	Journals []*finance.JournalPlan
	Epassi   []*finance.EpassiPlan
	Unknown  []Unknown
}

// Bank reports whether the batch has bank or Epassi files.
func (r Review) Bank() bool { return len(r.Journals)+len(r.Epassi) > 0 }

// Plan works out what every file would become, against the database as it
// is now. Member files get status unless a file's overrides say otherwise.
func Plan(ctx context.Context, q *labdb.Queries, files []File, status membership.Status, today date.Date) (Review, error) {
	return PlanWith(ctx, q, files, status, today, nil)
}

// PlanWith is Plan with the day bank and Epassi payments are to credit
// members from, for a lab that has none set yet.
func PlanWith(ctx context.Context, q *labdb.Queries, files []File, status membership.Status, today date.Date, creditFrom *date.Date) (Review, error) {
	var r Review
	for _, f := range files {
		k, reason, ok := Detect(f.Data)
		if !ok {
			r.Unknown = append(r.Unknown, Unknown{Name: f.Name, Reason: reason})
			continue
		}
		switch k.ID {
		case registry.Kind:
			p, err := PlanMember(ctx, q, f.Name, f.Data, status, today, f.Overrides)
			if err != nil {
				return Review{}, err
			}
			r.Members = append(r.Members, &p)
		case holvi.Kind:
			p, err := finance.PlanJournal(ctx, q, f.Name, f.Data, creditFrom)
			if err != nil {
				return Review{}, err
			}
			r.Journals = append(r.Journals, &p)
		case epassi.Kind:
			p, err := finance.PlanEpassi(ctx, q, f.Name, f.Data, creditFrom)
			if err != nil {
				return Review{}, err
			}
			r.Epassi = append(r.Epassi, &p)
		}
	}
	registry.CheckBatch(r.Members)
	slices.SortStableFunc(r.Members, func(a, b *registry.Plan) int {
		if a.Tier() != b.Tier() {
			return int(a.Tier()) - int(b.Tier())
		}
		return strings.Compare(a.FileName, b.FileName)
	})
	return r, nil
}

// PlanMember plans a registry member file, refusing one with payments that
// bank data credits from the day it starts: the same payment would be
// credited twice (see internal/finance).
func PlanMember(ctx context.Context, q *labdb.Queries, name string, data []byte, status membership.Status, today date.Date, o registry.Overrides) (registry.Plan, error) {
	p, err := registry.PlanFile(ctx, q, name, data, status, today, o)
	if err != nil {
		return p, err
	}
	return p, finance.CheckRegistryPlan(ctx, q, &p)
}
