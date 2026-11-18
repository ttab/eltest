// This test starts its own container on the eltest network, which needs the
// unexported pool and network, so it lives in the package under test.
//
//nolint:testpackage
package eltest

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ory/dockertest/v3"
	"github.com/ory/dockertest/v3/docker"
)

// TestMinioContainerEndpoint checks that another container can reach the S3
// server on Environment().ContainerEndpoint. That path broke unnoticed in
// v0.3.0, when MinIO rejected the docker-generated container name as a
// hostname, because the in-process client goes to localhost and kept working.
//
// An unauthenticated request is answered with 403 Access Denied by a server
// that accepts the hostname, and with 400 by one that rejects it, so the
// status is the whole check.
func TestMinioContainerEndpoint(t *testing.T) {
	versions := []string{
		Minio202509,
		MinioRustFS1_0_6,
	}

	bs, err := getBackingServices()
	Must(t, err, "get backing services")

	for _, tag := range versions {
		t.Run(tag, func(t *testing.T) {
			env := NewMinio(t, tag).Environment()

			status := fetchStatusFromContainer(t, bs,
				"http://"+env.ContainerEndpoint+"/")
			if !strings.Contains(status, " 403 ") {
				t.Fatalf("expected 403 from %s, got %q",
					env.ContainerEndpoint, status)
			}
		})
	}
}

// fetchStatusFromContainer requests url with busybox wget from a container on
// the eltest network, and returns the HTTP status line it got back.
func fetchStatusFromContainer(t *testing.T, bs *backingServices, url string) string {
	t.Helper()

	// The postgres image is alpine, so it has busybox wget, and it is
	// already mirrored and usually already pulled.
	res, err := bs.pool.RunWithOptions(&dockertest.RunOptions{
		Repository: postgresRepo,
		Tag:        Postgres18_6,
		Entrypoint: []string{"wget"},
		Cmd:        []string{"-S", "-O", "/dev/null", "-T", "10", url},
		NetworkID:  bs.network.Network.ID,
	})
	Must(t, err, "start the wget container")

	t.Cleanup(func() {
		err := bs.pool.Purge(res)
		if err != nil {
			t.Logf("purge the wget container: %v", err)
		}
	})

	// wget exits non-zero on a 4xx, which is the answer we expect, so the
	// exit code says nothing.
	_, err = bs.pool.Client.WaitContainer(res.Container.ID)
	Must(t, err, "wait for the wget container")

	var out bytes.Buffer

	err = bs.pool.Client.Logs(docker.LogsOptions{
		Container:    res.Container.ID,
		OutputStream: &out,
		ErrorStream:  &out,
		Stdout:       true,
		Stderr:       true,
	})
	Must(t, err, "read the wget output")

	for line := range strings.Lines(out.String()) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "HTTP/") {
			return line
		}
	}

	t.Fatalf("no HTTP status in the wget output:\n%s", out.String())

	return ""
}
