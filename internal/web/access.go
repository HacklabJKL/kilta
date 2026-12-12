package web

// The door access section of a member's page, and the board's forms on it.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
	"github.com/HacklabJKL/kilta/internal/web/views"
)

// Who may post a door access form: the board, or also the member themselves.
const (
	boardOnly = false
	orSelf    = true
)

func registerAccess(mux *http.ServeMux) {
	// The board's credential is active at once; a member's own waits for the
	// board's approval.
	mux.HandleFunc("POST /members/{id}/credentials", accessForm(views.DoCredential, orSelf, func(r *http.Request, l *lab.Lab, id int64, ch labdb.Change) error {
		c := labdb.NewCredential{
			Kind: r.FormValue("kind"), Value: r.FormValue("value"), Label: r.FormValue("label"), Taken: l.CredentialKinds(),
		}
		if auth.FromContext(r.Context()).Board {
			return credentialError(labdb.AddCredential(r.Context(), l.DB, id, c, ch))
		}
		return credentialError(labdb.RequestCredential(r.Context(), l.DB, id, c, ch))
	}))
	mux.HandleFunc("POST /members/{id}/credentials/{credential}/deactivate", credentialForm(boardOnly, labdb.DeactivateCredential))
	mux.HandleFunc("POST /members/{id}/credentials/{credential}/approve", credentialForm(boardOnly, labdb.ApproveCredential))
	// The member takes back a credential they sent in, or the board rejects it.
	mux.HandleFunc("POST /members/{id}/credentials/{credential}/withdraw", credentialForm(orSelf, labdb.WithdrawCredential))
	mux.HandleFunc("POST /members/{id}/capabilities", accessForm(views.DoCapability, boardOnly, func(r *http.Request, l *lab.Lab, id int64, ch labdb.Change) error {
		on, err := date.Parse(r.FormValue("on"))
		if err != nil {
			return errCapabilityInvalid
		}
		return capabilityError(labdb.GrantCapability(r.Context(), l.DB, id, r.FormValue("capability"), on, ch))
	}))
	mux.HandleFunc("POST /members/{id}/capabilities/{capability}/revoke", accessForm("", boardOnly, func(r *http.Request, l *lab.Lab, id int64, ch labdb.Change) error {
		on, err := date.Parse(r.FormValue("on"))
		if err != nil {
			return errCapabilityInvalid
		}
		return capabilityError(labdb.RevokeCapability(r.Context(), l.DB, id, r.PathValue("capability"), on, ch))
	}))
}

// credentialForm is a form that changes one of a member's credentials.
func credentialForm(self bool, change func(ctx context.Context, db *sql.DB, memberID, credentialID int64, ch labdb.Change) error) http.HandlerFunc {
	return accessForm("", self, func(r *http.Request, l *lab.Lab, id int64, ch labdb.Change) error {
		credential, err := strconv.ParseInt(r.PathValue("credential"), 10, 64)
		if err != nil {
			return errNotFound
		}
		return credentialError(change(r.Context(), l.DB, id, credential, ch))
	})
}

// A refused change, as the code the page shows a message for.
type refused string

func (r refused) Error() string { return string(r) }

const (
	errCredentialInvalid refused = "credential-invalid"
	errKindNotTaken      refused = "credential-kind"
	errCredentialHeld    refused = "credential-held"
	errCapabilityInvalid refused = "capability-invalid"
	errCapabilityHeld    refused = "capability-held"
	errNotFound          refused = "not-found"
)

func credentialError(err error) error {
	switch {
	case errors.Is(err, access.ErrKindNotTaken):
		return errKindNotTaken
	case errors.Is(err, access.ErrInvalid):
		return errCredentialInvalid
	case errors.Is(err, labdb.ErrConflict):
		return errCredentialHeld
	}
	return commonError(err)
}

func capabilityError(err error) error {
	switch {
	case errors.Is(err, access.ErrInvalid):
		return errCapabilityInvalid
	case errors.Is(err, labdb.ErrConflict):
		return errCapabilityHeld
	}
	return commonError(err)
}

func commonError(err error) error {
	if errors.Is(err, labdb.ErrNotFound) || errors.Is(err, labdb.ErrNoMember) {
		return errNotFound
	}
	return err
}

// accessForm handles one of the door access forms: the board's, or with
// self also the member's own. The change, then back to the member's page,
// with a message if the change was refused. A refused form the board opened
// with ?do= is opened again, with the message above it.
func accessForm(do string, self bool, change func(r *http.Request, l *lab.Lab, id int64, ch labdb.Change) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := auth.FromContext(r.Context())
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || v == nil || !(v.Board || self && v.Linked() && v.MemberID == id) {
			http.NotFound(w, r)
			return
		}
		if !v.Board {
			do = "" // a member has no ?do= forms: theirs is in the section
		}
		back := "/members/" + strconv.FormatInt(id, 10)
		err = change(r, lab.FromContext(r.Context()), id, labdb.Change{Actor: v.Actor()})
		var code refused
		switch {
		case errors.As(err, &code) && code == errNotFound && !memberExists(r.Context(), id):
			http.NotFound(w, r)
			return
		case errors.As(err, &code) && do != "":
			http.Redirect(w, r, back+"?"+url.Values{"do": {do}, "door": {string(code)}}.Encode(), http.StatusSeeOther)
			return
		case errors.As(err, &code):
			back += "?" + url.Values{"door": {string(code)}}.Encode()
		case err != nil:
			serverError(w, r, err)
			return
		}
		http.Redirect(w, r, back+"#door-access", http.StatusSeeOther)
	}
}

func memberExists(ctx context.Context, id int64) bool {
	_, err := lab.FromContext(ctx).Q.GetMember(ctx, id)
	return err == nil
}

// doorAccess is the door access section of member id's page.
func doorAccess(r *http.Request, id int64) (views.DoorAccessView, error) {
	ctx := r.Context()
	l := lab.FromContext(ctx)
	v := auth.FromContext(ctx)
	d := views.DoorAccessView{
		MemberID: id,
		Edit:     v.Board,
		Request:  !v.Board && v.Linked() && v.MemberID == id,
		Today:    l.Today(),
		Kinds:    l.CredentialKinds(),
	}
	if code := refused(r.URL.Query().Get("door")); code != "" && (d.Edit || d.Request) {
		d.Error = string(code)
	}
	creds, err := l.Q.CredentialsOfMember(ctx, id)
	if err != nil {
		return d, err
	}
	for _, c := range creds {
		d.Credentials = append(d.Credentials, views.CredentialLine{
			ID: c.ID, Kind: c.Kind, Value: c.Value, Label: c.Label.String, Active: c.Active == 1, Pending: c.Pending == 1,
		})
		if c.Pending == 1 {
			d.Waiting++
		}
	}
	grants, err := l.Q.CapabilitiesOfMember(ctx, id)
	if err != nil {
		return d, err
	}
	door := false
	for _, g := range grants {
		ag := access.Grant{Capability: g.Capability, GrantedOn: g.GrantedOn, RevokedOn: g.RevokedOn}
		d.Capabilities = append(d.Capabilities, views.CapabilityLine{
			Capability: g.Capability, GrantedOn: g.GrantedOn, RevokedOn: g.RevokedOn,
			InForce: ag.InForce(d.Today), Open: ag.Open(d.Today),
		})
		door = door || (g.Capability == access.DoorUnlock && ag.InForce(d.Today))
	}
	// A credential grants nothing by itself; say so when someone has one
	// but no door.unlock, so nobody wonders why the door stays shut.
	for _, c := range d.Credentials {
		d.Locked = d.Locked || (c.Active && !door)
	}
	d.Opens = door
	return d, nil
}
