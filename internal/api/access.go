package api

// Door access: members' credentials and capabilities, and the check a door
// controller makes.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/HacklabJKL/kilta/internal/access"
	"github.com/HacklabJKL/kilta/internal/auth"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// Credential is something a member opens the door with.
type Credential struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind" enum:"ssh,nfc,phone,mxid"`
	Value   string `json:"value" doc:"An SSH key is \"<type> <base64>\", without its comment." example:"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA…"`
	Label   string `json:"label,omitempty" example:"laptop"`
	Active  bool   `json:"active" doc:"A deactivated credential is kept, but opens nothing."`
	Pending bool   `json:"pending" doc:"Sent in by the member and waiting for the board's approval (approve-credential). Opens nothing until then; never also active."`
}

// CapabilityGrant is a grant of a capability to a member.
type CapabilityGrant struct {
	ID         int64      `json:"id,omitempty" doc:"A grant by hand's id; absent for one that comes with a plan."`
	Capability string     `json:"capability" example:"door.unlock"`
	GrantedOn  date.Date  `json:"grantedOn" format:"date" doc:"In force from this day."`
	RevokedOn  *date.Date `json:"revokedOn,omitempty" format:"date" doc:"No longer in force from this day."`
	Plan       string     `json:"plan,omitempty" doc:"The plan it comes with, while the subscription runs. Revoke it by ending the subscription."`
}

func registerAccess(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "add-credential",
		Method:      http.MethodPost,
		Path:        "/api/members/{id}/credentials",
		Summary:     "Give a member a credential",
		Description: "An SSH public key, an NFC tag, a phone number or a Matrix ID: one of the kinds the lab takes, as its " +
			"settings say, or 400. An SSH key is stored without its " +
			"comment, and the comment becomes the label unless one is given. A credential grants nothing by itself: " +
			"door.unlock comes with a plan that includes it, or by hand (grant-capability), and without it the member cannot get in. " +
			"A credential another member holds, active or not, is 409. " +
			"The board's credential is active at once; one the member had and was deactivated, or sent in and is " +
			"waiting, is made active. A member may send in their own: it is pending, and opens nothing until the " +
			"board approves it (approve-credential). Answers with the member.",
		Tags: []string{"Door access"},
	}, addCredential)

	huma.Register(api, huma.Operation{
		OperationID: "deactivate-credential",
		Method:      http.MethodDelete,
		Path:        "/api/members/{id}/credentials/{credentialId}",
		Summary:     "Deactivate a credential, or withdraw a pending one",
		Description: "The credential stops opening anything. It is kept, so the member's history can still name it, " +
			"and adding it again makes it active. Capabilities stay: a member with no active credential cannot open " +
			"the door anyway. A pending credential is removed instead, since it never opened anything: the board " +
			"rejects it, or the member takes back their own. A member may remove only their own pending ones. " +
			"Answers with the member.",
		Tags: []string{"Door access"},
	}, deactivateCredential)

	huma.Register(api, huma.Operation{
		OperationID: "approve-credential",
		Method:      http.MethodPost,
		Path:        "/api/members/{id}/credentials/{credentialId}/approve",
		Summary:     "Approve a credential a member sent in",
		Description: "A pending credential becomes active. It still opens the door only with door.unlock. One that " +
			"is already active is left as it is; one that is neither is 404. Answers with the member. Board only.",
		Tags: []string{"Door access"},
	}, approveCredential)

	huma.Register(api, huma.Operation{
		OperationID: "grant-capability",
		Method:      http.MethodPost,
		Path:        "/api/members/{id}/capabilities",
		Summary:     "Grant a capability",
		Description: "Grants a capability, such as door.unlock, from grantedOn (default today, in the lab's time zone). " +
			"For access that is not paid for (keyholders, the board, a trained laser user); paid access comes with a plan. " +
			"A member who already holds it is 409. Answers with the member. Board only.",
		Tags: []string{"Door access"},
	}, grantCapability)

	huma.Register(api, huma.Operation{
		OperationID: "revoke-capability",
		Method:      http.MethodDelete,
		Path:        "/api/members/{id}/capabilities/{capability}",
		Summary:     "Revoke a capability",
		Description: "The capability is no longer in force from the day `on` (default today, in the lab's time zone). " +
			"The grant is kept with the day it was revoked; nothing is deleted. Answers with the member. Board only.",
		Tags: []string{"Door access"},
	}, revokeCapability)

	huma.Register(api, huma.Operation{
		OperationID: "check-access",
		Method:      http.MethodPost,
		Path:        "/api/access/check",
		Summary:     "May a credential do this now?",
		Description: "For a door controller: open on 200 only. 200 with allowed true means yes; 403 with allowed false " +
			"and a reason means no; 400 means the credential could not be read. A credential opens the door when it " +
			"is active, its holder is a member today and holds the capability today (the lab's day). Balance does " +
			"not matter. The board may call this, and so may a token with one of the lab's door roles (`door` by " +
			"default), which may call nothing else because of that role.",
		Tags: []string{"Door access"},
	}, checkAccess)
}

// memberAccess is a member's credentials and capability grants.
func memberAccess(ctx context.Context, q *labdb.Queries, memberID int64) ([]Credential, []CapabilityGrant, error) {
	creds, err := q.CredentialsOfMember(ctx, memberID)
	if err != nil {
		return nil, nil, err
	}
	grants, err := labdb.MemberGrants(ctx, q, memberID)
	if err != nil {
		return nil, nil, err
	}
	outCreds := make([]Credential, len(creds))
	for i, c := range creds {
		outCreds[i] = Credential{ID: c.ID, Kind: c.Kind, Value: c.Value, Label: c.Label.String, Active: c.Active == 1, Pending: c.Pending == 1}
	}
	outGrants := make([]CapabilityGrant, len(grants))
	for i, g := range grants {
		outGrants[i] = CapabilityGrant{ID: g.ID, Capability: g.Capability, GrantedOn: g.GrantedOn, RevokedOn: g.RevokedOn, Plan: g.Plan}
	}
	return outCreds, outGrants, nil
}

// accessWriteInput is what every write to a member takes. Huma does not
// read parameters from an unexported embedded struct, so each input repeats
// the fields.
type accessWriteInput struct {
	ID      int64
	IfMatch string
	// The member may make this change to themselves, not only the board.
	Self bool
}

type addCredentialInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The member's version as read, quoted: \"4\". If the member has changed since, nothing is changed and the answer is 412."`
	Body    struct {
		Kind  string `json:"kind" doc:"ssh, nfc, phone or mxid."`
		Value string `json:"value" minLength:"1" example:"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA… someone@laptop"`
		Label string `json:"label,omitempty" doc:"For an SSH key, its comment if not given."`
	}
}

func addCredential(ctx context.Context, in *addCredentialInput) (*getMemberOutput, error) {
	return accessWrite(ctx, accessWriteInput{ID: in.ID, IfMatch: in.IfMatch, Self: true}, func(l *lab.Lab, ch labdb.Change) error {
		c := labdb.NewCredential{
			Kind: in.Body.Kind, Value: in.Body.Value, Label: strings.TrimSpace(in.Body.Label), Taken: l.CredentialKinds(),
		}
		if auth.FromContext(ctx).Board {
			return labdb.AddCredential(ctx, l.DB, in.ID, c, ch)
		}
		return labdb.RequestCredential(ctx, l.DB, in.ID, c, ch)
	})
}

type deactivateCredentialInput struct {
	ID           int64  `path:"id" minimum:"1"`
	IfMatch      string `header:"If-Match" doc:"The member's version as read, quoted: \"4\". If the member has changed since, nothing is changed and the answer is 412."`
	CredentialID int64  `path:"credentialId" minimum:"1"`
}

func deactivateCredential(ctx context.Context, in *deactivateCredentialInput) (*getMemberOutput, error) {
	return accessWrite(ctx, accessWriteInput{ID: in.ID, IfMatch: in.IfMatch, Self: true}, func(l *lab.Lab, ch labdb.Change) error {
		if auth.FromContext(ctx).Board {
			return labdb.DeactivateCredential(ctx, l.DB, in.ID, in.CredentialID, ch)
		}
		return labdb.WithdrawCredential(ctx, l.DB, in.ID, in.CredentialID, ch)
	})
}

type approveCredentialInput struct {
	ID           int64  `path:"id" minimum:"1"`
	IfMatch      string `header:"If-Match" doc:"The member's version as read, quoted: \"4\". If the member has changed since, nothing is changed and the answer is 412."`
	CredentialID int64  `path:"credentialId" minimum:"1"`
}

func approveCredential(ctx context.Context, in *approveCredentialInput) (*getMemberOutput, error) {
	return accessWrite(ctx, accessWriteInput{ID: in.ID, IfMatch: in.IfMatch}, func(l *lab.Lab, ch labdb.Change) error {
		return labdb.ApproveCredential(ctx, l.DB, in.ID, in.CredentialID, ch)
	})
}

type grantCapabilityInput struct {
	ID      int64  `path:"id" minimum:"1"`
	IfMatch string `header:"If-Match" doc:"The member's version as read, quoted: \"4\". If the member has changed since, nothing is changed and the answer is 412."`
	Body    struct {
		Capability string     `json:"capability" example:"door.unlock" doc:"Lower-case words joined by dots."`
		GrantedOn  *date.Date `json:"grantedOn,omitempty" format:"date" doc:"Default today."`
	}
}

func grantCapability(ctx context.Context, in *grantCapabilityInput) (*getMemberOutput, error) {
	return accessWrite(ctx, accessWriteInput{ID: in.ID, IfMatch: in.IfMatch}, func(l *lab.Lab, ch labdb.Change) error {
		on, err := accessDay(in.Body.GrantedOn, l)
		if err != nil {
			return err
		}
		return labdb.GrantCapability(ctx, l.DB, in.ID, in.Body.Capability, on, ch)
	})
}

type revokeCapabilityInput struct {
	ID         int64  `path:"id" minimum:"1"`
	IfMatch    string `header:"If-Match" doc:"The member's version as read, quoted: \"4\". If the member has changed since, nothing is changed and the answer is 412."`
	Capability string `path:"capability" example:"door.unlock"`
	On         string `query:"on" format:"date" doc:"The first day it is no longer in force. Default today."`
}

func revokeCapability(ctx context.Context, in *revokeCapabilityInput) (*getMemberOutput, error) {
	return accessWrite(ctx, accessWriteInput{ID: in.ID, IfMatch: in.IfMatch}, func(l *lab.Lab, ch labdb.Change) error {
		var on *date.Date
		if in.On != "" {
			d := date.Date(in.On)
			on = &d
		}
		day, err := accessDay(on, l)
		if err != nil {
			return err
		}
		return labdb.RevokeCapability(ctx, l.DB, in.ID, in.Capability, day, ch)
	})
}

// accessWrite makes one change to a member, as the board or, where in.Self
// allows, as the member themselves. It answers with the member as it is
// afterwards, as GET /api/members/{id} does.
func accessWrite(ctx context.Context, in accessWriteInput, change func(*lab.Lab, labdb.Change) error) (*getMemberOutput, error) {
	v := auth.FromContext(ctx)
	if v == nil || !(v.Board || in.Self && v.Linked() && v.MemberID == in.ID) {
		return nil, denied(v)
	}
	ch := labdb.Change{Actor: v.Actor()}
	if in.IfMatch != "" {
		v, err := strconv.ParseInt(strings.Trim(strings.TrimPrefix(strings.TrimSpace(in.IfMatch), "W/"), `"`), 10, 64)
		if err != nil || v < 1 {
			return nil, huma.Error400BadRequest(`If-Match must be a quoted version, like "4"`)
		}
		ch.IfVersion = v
	}
	if err := change(lab.FromContext(ctx), ch); err != nil {
		// Only the board learns which member holds a credential.
		var held *labdb.HeldError
		if !v.Board && errors.As(err, &held) {
			return nil, huma.Error409Conflict("someone already has this credential")
		}
		return nil, accessWriteError(err)
	}
	return getMember(ctx, &getMemberInput{ID: in.ID})
}

// accessWriteError turns a refused write into the API's answer.
func accessWriteError(err error) error {
	var stale *labdb.VersionConflictError
	switch {
	case errors.As(err, &stale):
		return huma.ErrorWithHeaders(huma.Error412PreconditionFailed(stale.Error()),
			http.Header{"ETag": {`"` + strconv.FormatInt(stale.Version, 10) + `"`}})
	case errors.Is(err, labdb.ErrNoMember):
		return huma.Error404NotFound("no such member")
	case errors.Is(err, labdb.ErrNotFound):
		return huma.Error404NotFound(accessErrorMessage(err, labdb.ErrNotFound))
	case errors.Is(err, labdb.ErrConflict):
		return huma.Error409Conflict(accessErrorMessage(err, labdb.ErrConflict))
	case errors.Is(err, access.ErrInvalid):
		return huma.Error400BadRequest(accessErrorMessage(err, access.ErrInvalid))
	}
	return err
}

// accessErrorMessage is an error's message without the sentinel's own word in front.
func accessErrorMessage(err, sentinel error) string {
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}

// accessDay is the day given, checked, or the lab's today.
func accessDay(d *date.Date, l *lab.Lab) (date.Date, error) {
	if d == nil {
		return l.Today(), nil
	}
	parsed, err := date.Parse(string(*d))
	if err != nil {
		return "", fmt.Errorf("%w: %v", access.ErrInvalid, err)
	}
	return parsed, nil
}

type checkAccessInput struct {
	Body struct {
		Kind       string `json:"kind,omitempty" doc:"ssh, nfc, phone or mxid. Anything else is 400."`
		Value      string `json:"value,omitempty" doc:"An SSH key may have a comment; it is ignored." example:"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA…"`
		Capability string `json:"capability,omitempty" default:"door.unlock"`
	}
}

type checkAccessOutput struct {
	Status int
	Body   struct {
		Allowed  bool   `json:"allowed"`
		MemberID int64  `json:"memberId,omitempty" doc:"Whose credential it is, if anyone's."`
		Reason   string `json:"reason" enum:"ok,unknown_token,membership_not_active,capability_not_granted,invalid_credential"`
	}
}

func checkAccess(ctx context.Context, in *checkAccessInput) (*checkAccessOutput, error) {
	if v := auth.FromContext(ctx); v == nil || !(v.Board || v.Door) {
		return nil, denied(v)
	}
	l := lab.FromContext(ctx)
	out := &checkAccessOutput{}
	capability := in.Body.Capability
	if capability == "" {
		capability = access.DoorUnlock
	}
	// SSH keys are compared without their comment, the way they are stored.
	value, _, err := access.Credential(in.Body.Kind, in.Body.Value)
	if err != nil {
		out.Status, out.Body.Reason = http.StatusBadRequest, "invalid_credential"
		return out, nil
	}
	d, err := labdb.CheckAccess(ctx, l.Q, in.Body.Kind, value, capability, l.Today())
	if err != nil {
		return nil, err
	}
	out.Status = http.StatusOK
	if !d.Allowed {
		out.Status = http.StatusForbidden
	}
	out.Body.Allowed, out.Body.MemberID, out.Body.Reason = d.Allowed, d.MemberID, string(d.Reason)
	return out, nil
}
