package store

// MigrateFS lets tests run their own migrations.
var MigrateFS = migrateFS

// MaxConns returns the size of the pool.
func MaxConns(s *Store) int32 { return s.pool.Config().MaxConns }
