package store

import "net/url"

// PostgresDSN adapts a connection string for the pgx driver. A transaction
// pooler (PgBouncer, Supabase port 6543) cannot keep prepared statements, and
// "pgbouncer=true" is a Prisma option that PostgreSQL itself rejects.
func PostgresDSN(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	q := u.Query()
	if q.Get("pgbouncer") == "true" || u.Port() == "6543" {
		q.Set("default_query_exec_mode", "exec")
	}
	q.Del("pgbouncer")
	u.RawQuery, u.ForceQuery = q.Encode(), false
	return u.String()
}
