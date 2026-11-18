package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/lab"
)

// setDoorRoles sets which roles at the provider may ask whether a credential
// opens the door, and nothing else: the role a door controller's own client
// carries. The roles are one space-separated argument, as KILTA_DOOR_ROLES
// gives them; an empty one leaves only the board.
func setDoorRoles(ctx context.Context, labs *lab.Registry, args []string) error {
	if len(args) != 2 {
		return errors.New(`usage: kilta lab door-roles SLUG "ROLE ..."`)
	}
	l, err := labs.BySlug(ctx, args[0])
	if err != nil {
		return err
	}
	roles := strings.Join(strings.Fields(args[1]), " ")
	if err := labs.Control().SetDoorRoles(ctx, controldb.SetDoorRolesParams{DoorRoles: roles, ID: l.ID}); err != nil {
		return err
	}
	if roles == "" {
		fmt.Printf("only the board may check door access in %s\n", l.Slug)
	} else {
		fmt.Printf("door roles in %s: %s\n", l.Slug, roles)
	}
	return nil
}
