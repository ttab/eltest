package eltest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/ory/dockertest/v3"
	"github.com/ory/dockertest/v3/docker"
)

const (
	minioRepo  = "ghcr.io/ttab/elephant-images/minio"
	rustfsRepo = "ghcr.io/ttab/elephant-images/rustfs"
)

// Tags for [NewMinio]. MinIO no longer publishes container images, so the
// MinIO tags are the last ones that will ever be mirrored. MinioRustFS1_0_6
// runs RustFS, an S3-compatible server, in their place: the [Minio] it
// returns has the same endpoints and credentials.
const (
	Minio202302      = "RELEASE.2023-02-22T18-23-45Z"
	Minio202509      = "RELEASE.2025-09-07T16-13-09Z"
	MinioRustFS1_0_6 = "rustfs:1.0.6"
)

// minioImageRef splits a minio tag into the repository and image tag to run,
// and reports whether the image is RustFS. A tag prefixed with "rustfs:" names
// an image in the RustFS repository, any other tag one in the MinIO
// repository.
func minioImageRef(tag string) (string, string, bool) {
	if rustfsTag, ok := strings.CutPrefix(tag, "rustfs:"); ok {
		return rustfsRepo, rustfsTag, true
	}

	return minioRepo, tag, false
}

func NewMinio(t T, tag string) *Minio {
	m, err := Bootstrap("minio-"+tag, &Minio{
		tag: tag,
	})
	Must(t, err, "bootstrap minio %s", tag)

	return m
}

type Minio struct {
	tag string
	res *dockertest.Resource
}

const (
	minioID     = "minioadmin"
	minioSecret = "minioadmin"
)

func (m *Minio) getS3Endpoint() string {
	return fmt.Sprintf("localhost:%s", m.res.GetPort("9000/tcp"))
}

func (m *Minio) getContainerS3Endpoint() string {
	hostname := strings.TrimPrefix(m.res.Container.Name, "/")

	return fmt.Sprintf("%s:9000", hostname)
}

type MinioEnvironment struct {
	Endpoint          string
	ContainerEndpoint string
	ID                string
	Secret            string
}

func (m *Minio) Client() (*minio.Client, error) {
	svc, err := minio.New(
		m.getS3Endpoint(),
		&minio.Options{
			Creds: credentials.NewStaticV4(
				minioID, minioSecret, "",
			),
			Secure: false,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create S3 client: %w", err)
	}

	return svc, nil
}

func (m *Minio) Environment() MinioEnvironment {
	return MinioEnvironment{
		Endpoint:          m.getS3Endpoint(),
		ContainerEndpoint: m.getContainerS3Endpoint(),
		ID:                minioID,
		Secret:            minioSecret,
	}
}

// CreateBucket with the given prefix and a suffix based on the test name.
func (m *Minio) CreateBucket(ctx context.Context, t T, prefix string) string {
	client, err := m.Client()
	Must(t, err, "create client")

	sane := strings.ToLower(sanitizeExp.ReplaceAllString(t.Name(), "-"))

	bucketName := prefix + "-" + sane

	err = client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
	Must(t, err, "create bucket %q", bucketName)

	return bucketName
}

func (m *Minio) SetUp(pool *dockertest.Pool, network *dockertest.Network) error {
	// Name the container ourselves. The container name is the hostname
	// other containers reach minio on, and docker's generated names are
	// "adjective_surname" -- minio refuses a request whose Host contains
	// an underscore with "400 InvalidRequest: Invalid Request (invalid
	// hostname)", so an unnamed container breaks every container-to-minio
	// caller while the in-process client on localhost keeps working.
	//
	// crypto/rand rather than math/rand only because gosec objects to the
	// latter; nothing here needs an unpredictable name, just a unique one.
	var suffix [8]byte

	_, err := rand.Read(suffix[:])
	if err != nil {
		return fmt.Errorf("generate container name: %w", err)
	}

	name := "minio-" + hex.EncodeToString(suffix[:])

	repo, tag, isRustFS := minioImageRef(m.tag)

	opts := dockertest.RunOptions{
		Repository: repo,
		Tag:        tag,
		Cmd:        []string{"server", "/data"},
		Name:       name,
		NetworkID:  network.Network.ID,
	}

	if isRustFS {
		// The RustFS entrypoint serves /data by default, and takes its
		// root credentials from the environment rather than defaulting
		// to minioadmin.
		opts.Cmd = nil
		opts.Env = []string{
			"RUSTFS_ACCESS_KEY=" + minioID,
			"RUSTFS_SECRET_KEY=" + minioSecret,
		}
	}

	res, err := pool.RunWithOptions(&opts, func(hc *docker.HostConfig) {
		hc.AutoRemove = true
	})
	if err != nil {
		return fmt.Errorf("failed to run minio container: %w", err)
	}

	m.res = res

	// Make sure that containers don't stick around for more than an hour,
	// even if in-process cleanup fails.
	_ = res.Expire(3600)

	client, err := m.Client()
	if err != nil {
		return fmt.Errorf("failed to create S3 client: %w", err)
	}

	err = pool.Retry(func() error {
		_, err = client.ListBuckets(context.Background())
		if err != nil {
			log.Println(err.Error())

			return fmt.Errorf("failed to list buckets: %w", err)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to connect to minio: %w", err)
	}

	return nil
}

func (m *Minio) Purge(pool *dockertest.Pool) error {
	if m.res == nil {
		return nil
	}

	err := pool.Purge(m.res)
	if err != nil {
		return fmt.Errorf(
			"failed to purge minio container: %w", err,
		)
	}

	return nil
}
