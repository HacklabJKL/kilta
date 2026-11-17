package controldb

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations is the schema of the control database, for db.Open.
var Migrations, _ = fs.Sub(migrations, "migrations")
