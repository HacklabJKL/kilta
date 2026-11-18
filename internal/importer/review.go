package importer

import (
	"context"
	"slices"
	"strings"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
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
	Unknown []Unknown
}

// Plan works out what every file would become, against the database as it
// is now. Member files get status unless a file's overrides say otherwise.
func Plan(ctx context.Context, q *labdb.Queries, files []File, status membership.Status, today date.Date) (Review, error) {
	var r Review
	for _, f := range files {
		k, reason, ok := Detect(f.Data)
		if !ok {
			r.Unknown = append(r.Unknown, Unknown{Name: f.Name, Reason: reason})
			continue
		}
		switch k.ID {
		case registry.Kind:
			p, err := registry.PlanFile(ctx, q, f.Name, f.Data, status, today, f.Overrides)
			if err != nil {
				return Review{}, err
			}
			r.Members = append(r.Members, &p)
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
