// Package lab finds which hacklab a request is for and opens its database.
//
// Every lab has its own SQLite file, named after its slug, next to a control
// database that lists the labs and the hostnames they answer on. A request's
// Host header picks the lab; handlers get it from the context and never choose
// a database themselves, so no code path can mix one lab's members into
// another's.
package lab

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
)

// Lab is one hacklab, with its own database.
type Lab struct {
	controldb.Lab
	DB *sql.DB
	Q  *labdb.Queries
	// Location is the lab's time zone.
	Location *time.Location

	registry *Registry // for changing the lab's settings; nil in some tests
}

// Today is the current day where the lab is.
func (l *Lab) Today() date.Date { return date.Today(l.Location) }

// New describes a lab to create.
type New struct {
	Slug     string
	Name     string
	Language string   // "fi" if empty
	TimeZone string   // "Europe/Helsinki" if empty
	Hosts    []string // without port
}

// Registry knows every lab and keeps their databases open.
type Registry struct {
	dir     string
	control *sql.DB
	q       *controldb.Queries

	mu  sync.Mutex
	dbs map[string]*sql.DB // by slug
}

// ErrNotFound means no lab answers on that hostname or slug.
var ErrNotFound = errors.New("no such lab")

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Open opens the control database in dir and every lab's database, applying
// migrations to each, so a schema problem stops the server at boot rather
// than on a lab's first request.
func Open(ctx context.Context, dir string) (*Registry, error) {
	control, err := db.Open(ctx, filepath.Join(dir, "kilta.db"), controldb.Migrations)
	if err != nil {
		return nil, err
	}
	r := &Registry{dir: dir, control: control, q: controldb.New(control), dbs: map[string]*sql.DB{}}
	labs, err := r.q.ListLabs(ctx)
	if err != nil {
		r.Close()
		return nil, err
	}
	for _, l := range labs {
		if _, err := r.open(ctx, l.Slug); err != nil {
			r.Close()
			return nil, err
		}
	}
	return r, nil
}

// Close closes every database.
func (r *Registry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	errs := []error{r.control.Close()}
	for _, d := range r.dbs {
		errs = append(errs, d.Close())
	}
	return errors.Join(errs...)
}

// Ping checks that the control database answers, for health checks.
func (r *Registry) Ping(ctx context.Context) error { return r.control.PingContext(ctx) }

// Control is the control database's queries, for administration commands.
func (r *Registry) Control() *controldb.Queries { return r.q }

// Create adds a lab and the hostnames it answers on, and creates its database.
func (r *Registry) Create(ctx context.Context, n New) (*Lab, error) {
	if !slugRE.MatchString(n.Slug) {
		return nil, fmt.Errorf("slug %q: use lower case letters, digits and dashes", n.Slug)
	}
	if n.Language == "" {
		n.Language = "fi"
	}
	if n.TimeZone == "" {
		n.TimeZone = "Europe/Helsinki"
	}
	if _, err := time.LoadLocation(n.TimeZone); err != nil {
		return nil, fmt.Errorf("time zone %q: %w", n.TimeZone, err)
	}
	err := db.Tx(ctx, r.control, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.CreateLab(ctx, controldb.CreateLabParams{
			Slug: n.Slug, Name: n.Name, DefaultLanguage: n.Language, TimeZone: n.TimeZone,
		})
		if err != nil {
			return err
		}
		for _, h := range n.Hosts {
			if err := q.AddHost(ctx, controldb.AddHostParams{Host: normaliseHost(h), LabID: row.ID}); err != nil {
				return fmt.Errorf("host %s: %w", h, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	l, err := r.BySlug(ctx, n.Slug)
	if err != nil {
		return nil, err
	}
	if err := labdb.SetUpAccounts(ctx, l.DB, n.Language); err != nil {
		return nil, fmt.Errorf("setting up the chart of accounts: %w", err)
	}
	return l, nil
}

// BySlug finds a lab by its slug.
func (r *Registry) BySlug(ctx context.Context, slug string) (*Lab, error) {
	row, err := r.q.GetLabBySlug(ctx, slug)
	return r.wrap(ctx, row, err)
}

// ForHost finds the lab that answers on a Host header.
func (r *Registry) ForHost(ctx context.Context, host string) (*Lab, error) {
	row, err := r.q.LabForHost(ctx, normaliseHost(host))
	return r.wrap(ctx, row, err)
}

func (r *Registry) wrap(ctx context.Context, row controldb.Lab, err error) (*Lab, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(row.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("lab %s: time zone: %w", row.Slug, err)
	}
	conn, err := r.open(ctx, row.Slug)
	if err != nil {
		return nil, err
	}
	return &Lab{Lab: row, DB: conn, Q: labdb.New(conn), Location: loc, registry: r}, nil
}

func (r *Registry) open(ctx context.Context, slug string) (*sql.DB, error) {
	if !slugRE.MatchString(slug) {
		return nil, fmt.Errorf("refusing to open a database for slug %q", slug)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.dbs[slug]; ok {
		return d, nil
	}
	d, err := db.Open(ctx, filepath.Join(r.dir, "lab-"+slug+".db"), labdb.Migrations)
	if err != nil {
		return nil, err
	}
	r.dbs[slug] = d
	return d, nil
}

// normaliseHost drops the port and any trailing dot, and lower-cases.
func normaliseHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

type ctxKey struct{}

// FromContext is the lab the request is for. Only nil outside a request.
func FromContext(ctx context.Context) *Lab {
	l, _ := ctx.Value(ctxKey{}).(*Lab)
	return l
}

// WithLab puts a lab in a context, for tests and commands.
func WithLab(ctx context.Context, l *Lab) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// Middleware finds the lab from the Host header. A hostname no lab answers on
// gets a 404 and never reaches a handler.
func (r *Registry) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		l, err := r.ForHost(req.Context(), req.Host)
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "No lab is set up on this address.", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "Internal error", http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, req.WithContext(WithLab(req.Context(), l)))
	})
}
