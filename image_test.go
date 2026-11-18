// This test needs the unexported dockertest resource to see which image a
// backing service actually runs, so it lives in the package under test.
//
//nolint:testpackage
package eltest

import (
	"strings"
	"testing"
)

// TestContainerImages checks that the backing services run the image tag
// they were created with. A service that forgets to store its tag hands
// dockertest an empty RunOptions.Tag, which resolves to ":latest" instead
// of the pinned release without failing anything.
//
// Only the tag is checked: which repository a service pulls from is an
// implementation detail that moves around, and asserting on it here just
// means updating this test whenever it does.
//
// The tags are the ones the round-trip tests use, so the containers are
// shared with them rather than started a second time.
func TestContainerImages(t *testing.T) {
	tests := []struct {
		name  string
		want  string
		image func(t T) string
	}{
		{
			name: "postgres",
			want: Postgres17_6,
			image: func(t T) string {
				return NewPostgres(t, Postgres17_6).res.Container.Config.Image
			},
		},
		{
			name: "pgvector",
			want: "pg18",
			image: func(t T) string {
				return NewPostgres(t, PostgresPGV18).res.Container.Config.Image
			},
		},
		{
			name: "minio",
			want: Minio202509,
			image: func(t T) string {
				return NewMinio(t, Minio202509).res.Container.Config.Image
			},
		},
		{
			name: "rustfs",
			want: "1.0.6",
			image: func(t T) string {
				return NewMinio(t, MinioRustFS1_0_6).res.Container.Config.Image
			},
		},
		{
			name: "opensearch",
			want: OpenSearch2_19,
			image: func(t T) string {
				return NewOpenSearch(t, OpenSearch2_19).res.Container.Config.Image
			},
		},
		{
			name: "valkey",
			want: Valkey8_0,
			image: func(t T) string {
				return NewValkey(t, Valkey8_0).res.Container.Config.Image
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			image := test.image(t)

			got, ok := imageTag(image)
			if !ok {
				t.Fatalf("running image %q has no tag, expected %q",
					image, test.want)
			}

			if got != test.want {
				t.Errorf("running image %q has the tag %q, expected %q",
					image, got, test.want)
			}
		})
	}
}

// imageTag returns the tag part of an image reference. A colon in the
// registry host of a reference like "localhost:5000/valkey" isn't a tag
// separator, so only a colon after the last slash counts.
func imageTag(image string) (string, bool) {
	sep := strings.LastIndex(image, ":")
	if sep == -1 || strings.Contains(image[sep+1:], "/") {
		return "", false
	}

	return image[sep+1:], true
}
