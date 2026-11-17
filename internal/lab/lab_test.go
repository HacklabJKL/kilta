package lab_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HacklabJKL/kilta/internal/lab"
)

func TestTheHostPicksTheLab(t *testing.T) {
	ctx := context.Background()
	reg, err := lab.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if _, err := reg.Create(ctx, lab.New{Slug: "jyvaskyla", Name: "Hacklab Jyväskylä", Hosts: []string{"jkl.example.test"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Create(ctx, lab.New{Slug: "helsinki", Name: "Helsinki Hacklab", Language: "en", Hosts: []string{"HKI.example.test"}}); err != nil {
		t.Fatal(err)
	}

	handler := reg.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(lab.FromContext(r.Context()).Slug))
	}))
	cases := map[string]string{
		"jkl.example.test":      "jyvaskyla",
		"jkl.example.test:8080": "jyvaskyla",
		"hki.example.test.":     "helsinki",
	}
	for host, want := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		handler.ServeHTTP(rec, req)
		if rec.Body.String() != want {
			t.Errorf("%s served %q, want %q", host, rec.Body.String(), want)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Host = "other.example.test"
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown host got %d", rec.Code)
	}
}

func TestSlugsMustBeSafeFileNames(t *testing.T) {
	ctx := context.Background()
	reg, _ := lab.Open(ctx, t.TempDir())
	defer reg.Close()
	for _, slug := range []string{"../etc", "Upper", "", "-dash", "a/b"} {
		if _, err := reg.Create(ctx, lab.New{Slug: slug, Name: "x"}); err == nil {
			t.Errorf("slug %q was accepted", slug)
		}
	}
}

func TestTimeZonesMustExist(t *testing.T) {
	ctx := context.Background()
	reg, _ := lab.Open(ctx, t.TempDir())
	defer reg.Close()
	if _, err := reg.Create(ctx, lab.New{Slug: "x", Name: "x", TimeZone: "Europe/Jyvaskyla"}); err == nil {
		t.Error("an unknown time zone was accepted")
	}
	l, err := reg.Create(ctx, lab.New{Slug: "y", Name: "y"})
	if err != nil || l.Location.String() != "Europe/Helsinki" {
		t.Errorf("default time zone = %v, %v", l, err)
	}
}

func TestLabsAreReopenedWithTheirData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	reg, _ := lab.Open(ctx, dir)
	reg.Create(ctx, lab.New{Slug: "jyvaskyla", Name: "Hacklab Jyväskylä", Hosts: []string{"jkl.example.test"}})
	reg.Close()

	reg, err := lab.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	l, err := reg.ForHost(ctx, "jkl.example.test")
	if err != nil || l.Name != "Hacklab Jyväskylä" {
		t.Errorf("reopened lab = %+v, %v", l, err)
	}
}
