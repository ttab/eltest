package eltest

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ory/dockertest/v3"
)

type BackingService interface {
	SetUp(pool *dockertest.Pool, network *dockertest.Network) error
	Purge(pool *dockertest.Pool) error
}

type T interface {
	Name() string
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(fn func())
}

func Must(t T, err error, actionFormat string, a ...any) {
	t.Helper()

	action := fmt.Sprintf(actionFormat, a...)

	if err != nil {
		t.Fatalf("failed: %s: %v", action, err)
	}
}

func PurgeBackingServices() error {
	backingM.Lock()
	defer backingM.Unlock()

	if back == nil {
		return nil
	}

	err := back.Purge()

	back = nil

	return err
}

var (
	backingM sync.Mutex
	back     *backingServices
	bErr     error
)

func getBackingServices() (*backingServices, error) {
	backingM.Lock()
	defer backingM.Unlock()

	if back != nil || bErr != nil {
		return back, bErr
	}

	back, bErr = createBackingServices()

	return back, bErr
}

// maxNetworkAttempts bounds the check-create-check loop below. It is a
// small number on purpose: every attempt past the first means another
// process created the network between our lookup and our create, and the
// iteration after that one finds it. A run that cannot converge in this
// many is not losing a race, it is talking to a docker that will not keep
// the network.
const maxNetworkAttempts = 10

func createBackingServices() (*backingServices, error) {
	pool, err := dockertest.NewPool("")
	if err != nil {
		return nil, fmt.Errorf("failed to create docker pool: %w", err)
	}

	err = pool.Client.Ping()
	if err != nil {
		return nil, fmt.Errorf("could not connect to docker: %w", err)
	}

	b := backingServices{
		pool:     pool,
		services: make(map[string]BackingService),
	}

	// Check, then create, then look again. The loop is the whole point:
	// the network is shared by every test binary on the machine, and
	// `go test ./...` starts as many of them at once as it has
	// parallelism for, so two processes reaching the create together is
	// the ordinary case rather than the unlucky one. The loser gets
	// docker's 409 - "network with name eltest already exists" - which
	// is not a failure to bootstrap but a report that somebody else did
	// it, and the next iteration's lookup is what turns that into the
	// network to use.
	//
	// Bounded, so that a docker that refuses to create the network for
	// any OTHER reason still fails the suite instead of spinning. The
	// last create error is what it fails with: by then the lookup has
	// also said the network is not there, so the create is the half that
	// explains why.
	var createErr error

	for attempt := 0; b.network == nil; attempt++ {
		if attempt > maxNetworkAttempts {
			return nil, fmt.Errorf(
				"create eltest network, %d attempts: %w",
				attempt, createErr)
		}

		networks, err := b.pool.NetworksByName("eltest")
		if err != nil {
			return nil, fmt.Errorf("check for eltest network: %w", err)
		}

		if len(networks) > 0 {
			network := networks[0]
			b.network = &network

			break
		}

		_, createErr = b.pool.CreateNetwork("eltest")
	}

	return &b, nil
}

type backingServices struct {
	pool    *dockertest.Pool
	network *dockertest.Network

	srvMutex sync.Mutex
	services map[string]BackingService
}

func Bootstrap[S BackingService](id string, srv S) (S, error) {
	return BootstrapService(id, srv, nil)
}

func BootstrapService[S BackingService](id string, srv S, localTo T) (S, error) {
	var zero S

	bs, err := getBackingServices()
	if err != nil {
		return zero, err
	}

	// Containers that are local to a test are cleaned up with the test
	// instead, don't add to bs.services.
	if localTo != nil {
		err = srv.SetUp(bs.pool, bs.network)
		if err != nil {
			return zero, fmt.Errorf("setup failed: %w", err)
		}

		localTo.Cleanup(func() {
			err := srv.Purge(bs.pool)
			if err != nil {
				localTo.Fatalf("clean up service %s: %v", id, err)
			}
		})

		return srv, nil
	}

	bs.srvMutex.Lock()
	defer bs.srvMutex.Unlock()

	existing, ok := bs.services[id]
	if ok {
		s, ok := existing.(S)
		if !ok {
			return zero, fmt.Errorf("type mismatch, expected %T got %T",
				srv, existing)
		}

		return s, nil
	}

	err = srv.SetUp(bs.pool, bs.network)
	if err != nil {
		return zero, fmt.Errorf("setup failed: %w", err)
	}

	bs.services[id] = srv

	return srv, nil
}

func (bs *backingServices) Purge() error {
	bs.srvMutex.Lock()
	defer bs.srvMutex.Unlock()

	var errs []error

	for id, srv := range bs.services {
		err := srv.Purge(bs.pool)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}

	bs.services = make(map[string]BackingService)

	return errors.Join(errs...)
}
