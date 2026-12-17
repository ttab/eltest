# Changelog

Everything from v0.4.0 onwards is documented here; earlier releases are not
reconstructed. The entries are derived from the release tags, and the linked
pull requests hold the detail.

## [v0.6.1] - 2026-12-17

Changes:

- Dependency upgrades: pgx to v5.13.0, minio-go to v7.4.1 and go-redis to
  v9.24.1. (#21)

## [v0.6.0] - 2026-11-18

Changes:

- New `MinioRustFS1_0_6` tag for `NewMinio`, which runs RustFS from the
  mirrored `rustfs/rustfs:1.0.6` image. MinIO has withdrawn its container
  images, so the existing MinIO tags are the last that will be mirrored;
  RustFS takes the same `minioadmin` credentials and `Environment()` is
  unchanged, so a suite moves over by changing the constant.
- New `PostgresPGV18` tag for `NewPostgres`, which runs Postgres 18 with the
  pgvector extension available, from the mirrored `pgvector/pgvector:pg18`
  image.

## [v0.5.0] - 2026-09-14

**Breaking:** the exported `ValkeyRepo` constant is gone. Code that named it
has to drop the reference; the repository a container runs from is no longer
configurable.

**Behaviour change (container images):** Postgres, MinIO and Valkey now run
from TT's mirror at `ghcr.io/ttab/elephant-images/` rather than from Docker
Hub, so test runs no longer hit Docker Hub's pull rate limits. The tags are
unchanged, and a tag that is not mirrored there fails to pull.

**Bug fix (parallel test binaries):** bootstrapping no longer fails when two
test binaries create the shared docker network at the same moment. The
check-create-check loop treated docker's `409 network with name eltest
already exists` as a hard error and returned it, when a 409 is the report
that another process won the race and the next iteration's lookup is what
resolves it. `go test ./...` starts as many test binaries as it has
parallelism for and they all bootstrap at once, so a suite with more than one
package that uses eltest could fail on a cold machine with
`bootstrap postgres ...: create eltest network: API error (409)` in every
package but one — most visibly in CI, where the network never exists to
begin with. The loop now retries, bounded at ten attempts, and reports the
last create error if it cannot converge.

## [v0.4.2] - 2026-09-07

**Bug fix (container-to-minio S3 access):** the minio container is named again,
so other containers can reach it. `SetUp` stopped passing a `Name` in v0.3.0,
which left docker to generate one of its `adjective_surname` names —
and `Environment().ContainerEndpoint` hands that name out as the hostname other
containers use. minio refuses a request whose `Host` contains an underscore
with `400 InvalidRequest: Invalid Request (invalid hostname)`, so every
container-to-minio caller has been failing since v0.3.0 while the in-process
client, which goes to `localhost`, kept working. A suite that starts a service
container against minio saw it fail its own S3 health check rather than
anything pointing here. The container is now named `minio-<random hex>`.

## [v0.4.1] - 2026-09-06

**Behaviour change (minio image):** `NewMinio` now runs the tag it is given. It
never stored the tag on the container options, so every minio container was
started from `minio/minio:latest` no matter whether `Minio202302` or
`Minio202509` was passed — the constant only kept the containers apart in the
bootstrap map. A suite pinned to an older release has in fact been testing
against whatever `latest` pointed at that day, and will now get the release it
asked for. `NewPostgres`, `NewOpenSearch` and `NewValkey` were unaffected.

Changes:

- A failure to clean up a test-local backing service now reports the underlying
  error instead of printing `%!w(...)`.

## [v0.4.0] - 2026-09-05

**Breaking (toolchain):** the module declares Go 1.26.8, so a consumer still
building with 1.25 has to move to 1.26 before it will build.

Changes:

- New `Postgres18_6` constant, `18.6-alpine3.24`, which is how a service starts
  testing against Postgres 18: pass it to `NewPostgres` in place of
  `Postgres17_6`. The existing constants are untouched, and the round-trip and
  tern migration tests run against both 17 and 18.
- Dependency upgrades: Go to 1.26.8, tern to v2.4.3, minio-go to v7.3.0,
  go-redis to v9.22.0, and the docker, OpenTelemetry and `golang.org/x` sets.
