package labdb

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations is the schema of a lab's database, for db.Open.
var Migrations, _ = fs.Sub(migrations, "migrations")
