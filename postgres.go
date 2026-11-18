package eltest

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/tern/v2/migrate"
	"github.com/ory/dockertest/v3"
	"github.com/ory/dockertest/v3/docker"
)

const (
	postgresRepo = "ghcr.io/ttab/elephant-images/postgres"
	pgvectorRepo = "ghcr.io/ttab/elephant-images/pgvector"
)

const (
	Postgres15_2  = "15.2"
	Postgres17_6  = "17.6-alpine3.22"
	Postgres18_6  = "18.6-alpine3.24"
	PostgresPGV18 = "pgvector:pg18"
)

// imageRef splits a postgres tag into the repository and image tag to run. A
// tag prefixed with "pgvector:" names an image in the pgvector repository,
// any other tag one in the plain postgres repository.
func imageRef(tag string) (string, string) {
	if pgvTag, ok := strings.CutPrefix(tag, "pgvector:"); ok {
		return pgvectorRepo, pgvTag
	}

	return postgresRepo, tag
}

func NewPostgres(t T, tag string) *Postgres {
	pg, err := Bootstrap("postgres-"+tag, &Postgres{
		tag: tag,
	})
	Must(t, err, "bootstrap postgres %s", tag)

	return pg
}

type Postgres struct {
	tag string
	res *dockertest.Resource
}

func (pg *Postgres) getPostgresURI(user, database string) string {
	return fmt.Sprintf(
		"postgres://%[1]s:%[1]s@localhost:%[3]s/%[2]s",
		user, database, pg.res.GetPort("5432/tcp"),
	)
}

func (pg *Postgres) getContainerPostgresURI(user, database string) string {
	hostname := strings.TrimPrefix(pg.res.Container.Name, "/")

	return fmt.Sprintf(
		"postgres://%[1]s:%[1]s@%[3]s:5432/%[2]s",
		user, database, hostname,
	)
}

type PGEnvironment struct {
	migrations fs.FS

	PostgresURI          string
	ContainerPostgresURI string
}

var sanitizeExp = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func (env *PGEnvironment) Migrator(ctx context.Context, t T, conn *pgx.Conn) *migrate.Migrator {
	t.Helper()

	m, err := migrate.NewMigrator(ctx, conn, "schema_vesion")
	Must(t, err, "create migrator")

	err = m.LoadMigrations(env.migrations)
	Must(t, err, "create load migrations")

	return m
}

const pgAdminUser = "eltest"

func (pg *Postgres) Database(
	t T,
	name string,
	migrations fs.FS,
	runMigrations bool,
) PGEnvironment {
	t.Helper()

	ctx := context.Background()

	adminConn, err := pgx.Connect(ctx,
		pg.getPostgresURI(pgAdminUser, pgAdminUser))
	Must(t, err, "open postgres admin connection")

	defer func() {
		err := adminConn.Close(ctx)
		Must(t, err, "close admin connection")
	}()

	sane := strings.ToLower(
		sanitizeExp.ReplaceAllString(
			t.Name()+"_"+name, "_",
		),
	)

	_, err = adminConn.Exec(ctx, fmt.Sprintf(`
CREATE ROLE %q WITH LOGIN PASSWORD '%s' REPLICATION`,
		sane, sane))
	Must(t, err, "create user")

	_, err = adminConn.Exec(ctx,
		"CREATE DATABASE "+sane+" WITH OWNER "+sane)
	Must(t, err, "create database")

	env := PGEnvironment{
		migrations:           migrations,
		PostgresURI:          pg.getPostgresURI(sane, sane),
		ContainerPostgresURI: pg.getContainerPostgresURI(sane, sane),
	}

	conn, err := pgx.Connect(ctx, env.PostgresURI)
	Must(t, err, "open postgres user connection")

	err = conn.Ping(ctx)
	Must(t, err, "ping postgres user connection")

	defer func() {
		err := conn.Close(ctx)
		Must(t, err, "close user connection")
	}()

	if runMigrations {
		m := env.Migrator(ctx, t, conn)

		err = m.Migrate(ctx)
		Must(t, err, "migrate to current DB schema")
	}

	return env
}

func (pg *Postgres) SetUp(pool *dockertest.Pool, network *dockertest.Network) error {
	repo, tag := imageRef(pg.tag)

	res, err := pool.RunWithOptions(&dockertest.RunOptions{
		Repository: repo,
		Tag:        tag,
		Env: []string{
			"POSTGRES_USER=" + pgAdminUser,
			"POSTGRES_PASSWORD=" + pgAdminUser,
		},
		Cmd: []string{
			"-c", "wal_level=logical",
		},
		NetworkID: network.Network.ID,
	}, func(hc *docker.HostConfig) {
		hc.AutoRemove = true
	})
	if err != nil {
		return fmt.Errorf("failed to run postgres container: %w", err)
	}

	pg.res = res

	// Make sure that containers don't stick around for more than an hour,
	// even if in-process cleanup fails.
	_ = res.Expire(3600)

	err = pool.Retry(func() error {
		conn, err := pgx.Connect(context.Background(),
			pg.getPostgresURI(pgAdminUser, pgAdminUser))
		if err != nil {
			return fmt.Errorf("failed to create postgres connection: %w", err)
		}

		err = conn.Ping(context.Background())
		if err != nil {
			log.Println(err.Error())

			return fmt.Errorf("failed to ping database: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to connect to postgres: %w", err)
	}

	return nil
}

func (pg *Postgres) Purge(pool *dockertest.Pool) error {
	if pg.res == nil {
		return nil
	}

	err := pool.Purge(pg.res)
	if err != nil {
		return fmt.Errorf(
			"failed to purge postgres container: %w", err,
		)
	}

	return nil
}
