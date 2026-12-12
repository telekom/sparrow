// SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH
//
// SPDX-License-Identifier: Apache-2.0

package targets

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/telekom/sparrow/pkg/checks"
	"github.com/telekom/sparrow/pkg/sparrow/targets/remote"
	remotemock "github.com/telekom/sparrow/pkg/sparrow/targets/remote/test"
)

// blockingInteractor blocks inside FetchFiles until release is closed, so tests
// can observe behavior while a remote fetch is in progress. It signals started
// once the first fetch has begun.
type blockingInteractor struct {
	started     chan struct{}
	release     chan struct{}
	startedOnce sync.Once
	deleted     atomic.Bool
}

func (b *blockingInteractor) FetchFiles(ctx context.Context) ([]checks.GlobalTarget, error) {
	b.startedOnce.Do(func() { close(b.started) })
	select {
	case <-b.release:
		return []checks.GlobalTarget{{Url: "https://test", LastSeen: time.Now()}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (b *blockingInteractor) PutFile(context.Context, remote.File) error  { return nil }
func (b *blockingInteractor) PostFile(context.Context, remote.File) error { return nil }
func (b *blockingInteractor) DeleteFile(context.Context, remote.File) error {
	b.deleted.Store(true)
	return nil
}

const (
	testCheckInterval        = 100 * time.Millisecond
	testRegistrationInterval = 150 * time.Millisecond
	testUpdateInterval       = 150 * time.Millisecond
)

// Test_gitlabTargetManager_refreshTargets tests that the refreshTargets method
// will fetch the targets from the remote instance and update the local
// targets list. When an unhealthyTheshold is set, it will also unregister
// unhealthy targets
func Test_gitlabTargetManager_refreshTargets(t *testing.T) {
	now := time.Now()
	tooOld := now.Add(-time.Hour * 2)

	tests := []struct {
		name                    string
		mockTargets             []checks.GlobalTarget
		expectedHealthy         []checks.GlobalTarget
		expectedRegisteredAfter bool
		wantErr                 error
	}{
		{
			name:            "success with 0 targets",
			mockTargets:     []checks.GlobalTarget{},
			expectedHealthy: []checks.GlobalTarget{},
		},
		{
			name: "success with 1 healthy target",
			mockTargets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
			},
			expectedHealthy: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
			},
			expectedRegisteredAfter: true,
		},
		{
			name: "success with 1 unhealthy target",
			mockTargets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: tooOld,
				},
			},
			expectedRegisteredAfter: true,
		},
		{
			name: "success with 1 healthy and 1 unhealthy targets",
			mockTargets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
				{
					Url:      "https://test2",
					LastSeen: tooOld,
				},
			},
			expectedHealthy: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
			},
			expectedRegisteredAfter: true,
		},
		{
			name:            "failure getting targets",
			mockTargets:     nil,
			expectedHealthy: nil,
			wantErr:         fmt.Errorf("failed to fetch files"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interactor := remotemock.New(tt.mockTargets)
			if tt.wantErr != nil {
				interactor.SetFetchFilesErr(tt.wantErr)
			}
			gtm := &manager{
				targets:        nil,
				interactor:     interactor,
				name:           "test",
				cfg:            General{UnhealthyThreshold: time.Hour, Scheme: "https"},
				metrics:        newMetrics(),
				targetsChanged: nil, // not testing channel functionality
			}
			if err := gtm.refreshTargets(context.Background()); (err != nil) != (tt.wantErr != nil) {
				t.Fatalf("refreshTargets() error = %v, wantErr %v", err, tt.wantErr)
			}

			if gtm.registered != tt.expectedRegisteredAfter {
				t.Fatalf("expected registered to be %v, got %v", tt.expectedRegisteredAfter, gtm.registered)
			}
		})
	}
}

// Test_gitlabTargetManager_refreshTargets_No_Threshold tests that the
// refreshTargets method will not unregister unhealthy targets if the
// unhealthyThreshold is 0
func Test_gitlabTargetManager_refreshTargets_No_Threshold(t *testing.T) {
	tests := []struct {
		name                    string
		mockTargets             []checks.GlobalTarget
		expectedHealthy         []checks.GlobalTarget
		expectedRegisteredAfter bool
		wantErr                 error
	}{
		{
			name: "success with 1 target",
			mockTargets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: time.Now().Add(-time.Hour * 24),
				},
			},
			expectedHealthy: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: time.Now().Add(-time.Hour * 2),
				},
			},
			expectedRegisteredAfter: true,
		},
		{
			name: "success with 2 old targets",
			mockTargets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: time.Now().Add(-time.Hour * 24),
				},
				{
					Url:      "https://test2",
					LastSeen: time.Now().Add(-time.Hour * 24),
				},
			},
			expectedHealthy: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: time.Now().Add(-time.Hour * 24),
				},
				{
					Url:      "https://test2",
					LastSeen: time.Now().Add(-time.Hour * 24),
				},
			},
			expectedRegisteredAfter: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interactor := remotemock.New(tt.mockTargets)
			gtm := &manager{
				targets:        nil,
				interactor:     interactor,
				name:           "test",
				cfg:            General{UnhealthyThreshold: 0, Scheme: "https"},
				metrics:        newMetrics(),
				targetsChanged: nil, // not testing channel functionality
			}
			if err := gtm.refreshTargets(context.Background()); (err != nil) != (tt.wantErr != nil) {
				t.Fatalf("refreshTargets() error = %v, wantErr %v", err, tt.wantErr)
			}

			if gtm.registered != tt.expectedRegisteredAfter {
				t.Fatalf("expected registered to be %v, got %v", tt.expectedRegisteredAfter, gtm.registered)
			}
		})
	}
}

func Test_manager_refreshTargets_SelfDiscovery(t *testing.T) {
	tests := []struct {
		name string
		url  string
		self bool
	}{
		{name: "same name", url: "https://sparrow.com", self: true},
		{name: "host case", url: "https://Sparrow.com", self: true},
		{name: "root slash", url: "https://sparrow.com/", self: true},
		{name: "same name on another port", url: "https://sparrow.com:8443", self: true},
		{name: "different name", url: "https://other.example.com"},
		{name: "name is only a prefix", url: "https://sparrow.com.other.example.com"},
		{name: "invalid URL", url: "https://sparrow.com:invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interactor := remotemock.New([]checks.GlobalTarget{{Url: tt.url, LastSeen: time.Now()}})
			m := &manager{
				name:       "sparrow.com",
				cfg:        General{Scheme: "https"},
				interactor: interactor,
				metrics:    newMetrics(),
			}

			require.NoError(t, m.refreshTargets(t.Context()))
			assert.Equal(t, tt.self, m.registered)
			require.NoError(t, m.register(t.Context()))
			assert.Equal(t, !tt.self, interactor.PostFileCalled(), "an existing registration must not be recreated")
		})
	}
}

func Test_gitlabTargetManager_GetTargets(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name    string
		targets []checks.GlobalTarget
		want    []checks.GlobalTarget
	}{
		{
			name:    "success with 0 targets",
			targets: nil,
			want:    nil,
		},
		{
			name: "success with 1 target",
			targets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
			},
			want: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
			},
		},
		{
			name: "success with 2 targets",
			targets: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
				{
					Url:      "https://test2",
					LastSeen: now,
				},
			},
			want: []checks.GlobalTarget{
				{
					Url:      "https://test",
					LastSeen: now,
				},
				{
					Url:      "https://test2",
					LastSeen: now,
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gtm := &manager{
				targets:        tt.targets,
				targetsChanged: nil, // not testing channel functionality
			}
			got := gtm.GetTargets()

			if len(got) != len(tt.want) {
				t.Fatalf("GetTargets() got = %v, want %v", got, tt.want)
			}

			for i := range got {
				if got[i].Url != tt.want[i].Url {
					t.Fatalf("GetTargets() got = %v, want %v", got, tt.want)
				}
				if !got[i].LastSeen.Equal(tt.want[i].LastSeen) {
					t.Fatalf("GetTargets() got = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

// Test_gitlabTargetManager_registerSparrow tests that the register method will
// register the sparrow instance in the remote instance
func Test_gitlabTargetManager_register(t *testing.T) {
	tests := []struct {
		name       string
		wantErr    bool
		wantPutErr bool
	}{
		{
			name: "success",
		},
		{
			name:       "failure - failed to register",
			wantErr:    true,
			wantPutErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			glmock := remotemock.New(nil)
			if tt.wantPutErr {
				glmock.SetPostFileErr(fmt.Errorf("failed to register"))
			}
			gtm := &manager{
				interactor:     glmock,
				metrics:        newMetrics(),
				targetsChanged: nil, // not testing channel functionality
			}
			if err := gtm.register(context.Background()); (err != nil) != tt.wantErr {
				t.Fatalf("register() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr {
				if !gtm.registered {
					t.Fatalf("register() did not register the instance")
				}
			}
		})
	}
}

// Test_gitlabTargetManager_update tests that the update
// method will update the registration of the sparrow instance in the remote instance
func Test_gitlabTargetManager_update(t *testing.T) {
	tests := []struct {
		name         string
		wantPutError bool
	}{
		{
			name: "success - update registration",
		},
		{
			name:         "failure - failed to update registration",
			wantPutError: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			glmock := remotemock.New(nil)
			if tt.wantPutError {
				glmock.SetPutFileErr(fmt.Errorf("failed to update registration"))
			}
			gtm := &manager{
				interactor:     glmock,
				registered:     true,
				targetsChanged: nil, // not testing channel functionality
			}
			wantErr := tt.wantPutError
			if err := gtm.update(context.Background()); (err != nil) != wantErr {
				t.Fatalf("update() error = %v, wantErr %v", err, wantErr)
			}
		})
	}
}

// Test_gitlabTargetManager_Reconcile_success tests that the Reconcile method
// will register the target if it is not registered yet and update the
// registration if it is already registered
func Test_gitlabTargetManager_Reconcile_success(t *testing.T) {
	tests := []struct {
		name          string
		registered    bool
		wantPostError bool
		wantPutError  bool
	}{
		{
			name: "success - first registration",
		},
		{
			name:       "success - update registration",
			registered: true,
		},
	}

	testTarget := "https://some.target"
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      testTarget,
				LastSeen: time.Now(),
			},
		},
	)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gtm := mockGitlabTargetManager(glmock, "test")
			ctx := context.Background()
			go func() {
				err := gtm.Reconcile(ctx)
				if err != nil {
					t.Error("Reconcile() should not have returned an error")
					return
				}
			}()

			time.Sleep(testUpdateInterval * 2)
			if gtm.GetTargets()[0].Url != testTarget {
				t.Fatalf("Reconcile() did not receive the correct target")
			}

			gtm.mu.Lock()
			if !gtm.registered {
				t.Fatalf("Reconcile() did not register")
			}
			gtm.mu.Unlock()

			err := gtm.Shutdown(ctx)
			if err != nil {
				t.Fatalf("Reconcile() failed to shutdown")
			}
		})
	}
}

// Test_gitlabTargetManager_Reconcile_Registration_Update tests that the Reconcile
// method will register the sparrow, and then update the registration after the
// registration interval has passed
func Test_gitlabTargetManager_Reconcile_Registration_Update(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")
	gtm.cfg.RegistrationInterval = 10 * time.Millisecond
	gtm.cfg.UpdateInterval = 100 * time.Millisecond

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	timeout := time.After(gtm.cfg.UpdateInterval * 3)
	select {
	case <-timeout:
		gtm.mu.Lock()
		if !gtm.registered {
			t.Fatalf("Reconcile() should be registered")
		}
		gtm.mu.Unlock()

		// check that the post call was made once, to create the registration
		if glmock.PostFileCount() != 1 {
			t.Fatalf("Reconcile() should have registered the instance once")
		}

		// check that the put call was made twice, to update the registration
		if glmock.PutFileCount() != 2 {
			t.Fatalf("Reconcile() should have updated the registration twice")
		}

		gtm.mu.Lock()
		if !gtm.registered {
			t.Fatalf("Reconcile() should have registered the sparrow")
		}
		gtm.mu.Unlock()

		err := gtm.Shutdown(ctx)
		if err != nil {
			t.Fatalf("Reconcile() failed to shutdown")
		}
	default:
	}

	t.Logf("Reconcile() successfully registered and updated the sparrow")
}

// Test_gitlabTargetManager_Reconcile_failure tests that the Reconcile method
// will handle API failures gracefully
func Test_gitlabTargetManager_Reconcile_failure(t *testing.T) {
	tests := []struct {
		name       string
		registered bool
		targets    []checks.GlobalTarget
		postErr    error
		putError   error
	}{
		{
			name:    "failure - failed to register",
			postErr: errors.New("failed to register"),
		},
		{
			name:       "failure - failed to update registration",
			registered: true,
			putError:   errors.New("failed to update registration"),
			targets: []checks.GlobalTarget{
				{
					Url:      "https://some.sparrow",
					LastSeen: time.Now(),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			glmock := remotemock.New(tt.targets)

			gtm := mockGitlabTargetManager(glmock, "test")
			glmock.SetPostFileErr(tt.postErr)
			glmock.SetPutFileErr(tt.putError)

			ctx := context.Background()
			go func() {
				err := gtm.Reconcile(ctx)
				if err != nil {
					t.Error("Reconcile() should not have returned an error")
					return
				}
			}()

			time.Sleep(time.Millisecond * 300)

			gtm.mu.Lock()
			if tt.postErr != nil && gtm.registered {
				t.Fatalf("Reconcile() should not have registered")
			}

			if tt.putError != nil && !gtm.registered {
				t.Fatalf("Reconcile() should still be registered")
			}
			gtm.mu.Unlock()

			err := gtm.Shutdown(ctx)
			if err != nil {
				t.Fatalf("Reconcile() failed to shutdown")
			}
		})
	}
}

// Test_gitlabTargetManager_Reconcile_Context_Canceled tests that the Reconcile
// method will shutdown gracefully when the context is canceled.
func Test_gitlabTargetManager_Reconcile_Context_Canceled(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		err := gtm.Reconcile(ctx)
		if err == nil {
			t.Error("Reconcile() should have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)
	cancel()
	time.Sleep(time.Millisecond * 250)

	gtm.mu.Lock()
	if !gtm.registered {
		t.Fatalf("Reconcile() should still be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if !glmock.PostFileCalled() || !glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should have made calls to the gitlab API")
	}
}

// Test_gitlabTargetManager_Reconcile_Context_Done tests that the Reconcile
// method will shut down gracefully when the context is done.
func Test_gitlabTargetManager_Reconcile_Context_Done(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond*10)
	defer cancel()
	go func() {
		err := gtm.Reconcile(ctx)
		if err == nil {
			t.Error("Reconcile() should have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 15)

	gtm.mu.Lock()
	if gtm.registered {
		t.Fatalf("Reconcile() should not be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if glmock.PostFileCalled() || glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should not have made calls to the gitlab API")
	}
}

// Test_gitlabTargetManager_Reconcile_Shutdown tests that the Reconcile
// method will shut down gracefully when the Shutdown method is called.
func Test_gitlabTargetManager_Reconcile_Shutdown(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)

	err := gtm.Shutdown(ctx)
	if err != nil {
		t.Fatalf("Reconcile() failed to shutdown")
	}

	gtm.mu.Lock()
	if gtm.registered {
		t.Fatalf("Reconcile() should not be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if !glmock.PostFileCalled() || !glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should have made calls to the gitlab API")
	}
}

// Test_gitlabTargetManager_Reconcile_Shutdown_Fail_Unregister tests that the Reconcile
// method will fail the graceful shutdown when the Shutdown method is called
// and the unregistering fails.
func Test_gitlabTargetManager_Reconcile_Shutdown_Fail_Unregister(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")
	glmock.SetDeleteFileErr(errors.New("gitlab API error"))

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)

	err := gtm.Shutdown(ctx)
	if err == nil {
		t.Fatalf("Reconcile() should have failed to shutdown")
	}

	gtm.mu.Lock()
	// instance should still be registered because the unregister failed
	if !gtm.registered {
		t.Fatalf("Reconcile() should still be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if !glmock.PostFileCalled() || !glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should have made calls to the gitlab API")
	}
}

// Test_gitlabTargetManager_Reconcile_No_Registration tests that the Reconcile
// method will not register the instance if the registration interval is 0
func Test_gitlabTargetManager_Reconcile_No_Registration(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")
	gtm.cfg.RegistrationInterval = 0

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)

	gtm.mu.Lock()
	if gtm.registered {
		t.Fatalf("Reconcile() should not be registered")
	}
	gtm.mu.Unlock()

	// check that no calls were made
	if glmock.PostFileCalled() || glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should not have registered the instance")
	}
}

// Test_gitlabTargetManager_Reconcile_No_Update tests that the Reconcile
// method will not update the registration if the update interval is 0
func Test_gitlabTargetManager_Reconcile_No_Update(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")
	gtm.cfg.UpdateInterval = 0

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)

	gtm.mu.Lock()
	if !gtm.registered {
		t.Fatalf("Reconcile() should be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should not have updated the registration")
	}
	if glmock.PostFileCount() != 1 {
		t.Fatalf("Reconcile() should have registered the instance")
	}
}

// Test_gitlabTargetManager_Reconcile_No_Registration_No_Update tests that the Reconcile
// method will not register the instance if the registration interval is 0
// and will not update the registration if the update interval is 0
func Test_gitlabTargetManager_Reconcile_No_Registration_No_Update(t *testing.T) {
	glmock := remotemock.New(
		[]checks.GlobalTarget{
			{
				Url:      "https://some.sparrow",
				LastSeen: time.Now(),
			},
		},
	)

	gtm := mockGitlabTargetManager(glmock, "test")
	gtm.cfg.RegistrationInterval = 0
	gtm.cfg.UpdateInterval = 0

	ctx := context.Background()
	go func() {
		err := gtm.Reconcile(ctx)
		if err != nil {
			t.Error("Reconcile() should not have returned an error")
			return
		}
	}()

	time.Sleep(time.Millisecond * 250)

	gtm.mu.Lock()
	if gtm.registered {
		t.Fatalf("Reconcile() should not be registered")
	}
	gtm.mu.Unlock()

	// assert mock calls
	if glmock.PostFileCalled() {
		t.Fatalf("Reconcile() should not have registered the instance")
	}
	if glmock.PutFileCalled() {
		t.Fatalf("Reconcile() should not have updated the registration")
	}
}

// Test_manager_refreshTargets_DoesNotBlockReaders verifies that the remote
// fetch in refreshTargets does not hold the lock, so GetTargets (and therefore
// the sparrow main loop) stays responsive even while a slow backend is being
// queried.
func Test_manager_refreshTargets_DoesNotBlockReaders(t *testing.T) {
	bi := &blockingInteractor{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	gtm := &manager{
		interactor:     bi,
		name:           "test",
		cfg:            General{UnhealthyThreshold: time.Hour, Scheme: "https"},
		metrics:        newMetrics(),
		targetsChanged: nil,
	}

	refreshDone := make(chan struct{})
	go func() {
		_ = gtm.refreshTargets(context.Background())
		close(refreshDone)
	}()

	// Wait until the fetch is in progress; if the lock were held across the
	// fetch, GetTargets below would block until release.
	<-bi.started

	got := make(chan int, 1)
	go func() { got <- len(gtm.GetTargets()) }()

	select {
	case <-got:
		// GetTargets returned promptly: the lock is not held during the fetch.
	case <-time.After(time.Second):
		t.Fatal("GetTargets() blocked while refreshTargets was fetching")
	}

	close(bi.release)
	<-refreshDone

	if len(gtm.GetTargets()) != 1 {
		t.Fatalf("expected 1 target after refresh, got %d", len(gtm.GetTargets()))
	}
}

// Test_manager_Shutdown_DuringFetch verifies that a fetch still in flight when
// Shutdown runs neither re-registers the instance nor keeps Reconcile running.
func Test_manager_Shutdown_DuringFetch(t *testing.T) {
	bi := &blockingInteractor{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	gtm := &manager{
		interactor: bi,
		name:       "test",
		done:       make(chan struct{}),
		registered: true,
		cfg:        General{CheckInterval: 10 * time.Millisecond, UnhealthyThreshold: time.Hour, Scheme: "https"},
		metrics:    newMetrics(),
	}
	gtm.metrics.registered.Set(1)

	reconcileDone := make(chan error, 1)
	go func() { reconcileDone <- gtm.Reconcile(t.Context()) }()
	<-bi.started

	if err := gtm.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if !bi.deleted.Load() {
		t.Error("Shutdown() did not delete the registration file")
	}
	close(bi.release)

	select {
	case err := <-reconcileDone:
		if err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Reconcile() did not stop after Shutdown")
	}

	gtm.mu.RLock()
	defer gtm.mu.RUnlock()
	if gtm.registered {
		t.Error("fetch in flight during Shutdown re-registered the instance")
	}
	if got := testutil.ToFloat64(gtm.metrics.registered); got != 0 {
		t.Errorf("registered metric = %v, want 0", got)
	}
	if len(gtm.targets) != 0 {
		t.Errorf("targets of a fetch in flight during Shutdown were stored: %v", gtm.targets)
	}
}

func mockGitlabTargetManager(g *remotemock.MockClient, name string) *manager { //nolint: unparam // irrelevant
	return &manager{
		targets:        nil,
		mu:             sync.RWMutex{},
		done:           make(chan struct{}, 1),
		interactor:     g,
		name:           name,
		metrics:        newMetrics(),
		targetsChanged: nil, // not testing channel functionality
		cfg: General{
			CheckInterval:        100 * time.Millisecond,
			UnhealthyThreshold:   1 * time.Second,
			RegistrationInterval: testRegistrationInterval,
			UpdateInterval:       testUpdateInterval,
		},
		registered: false,
	}
}

// TestManagerTargetsChangedNotification tests that the manager signals through
// the targetsChanged channel when targets are added, removed, or become unhealthy
func TestManagerTargetsChangedNotification(t *testing.T) {
	ctx := context.Background()
	now := time.Now()

	tests := []struct {
		name           string
		initialTargets []checks.GlobalTarget
		updatedTargets []checks.GlobalTarget
		expectSignal   bool
		description    string
	}{
		{
			name: "no signal when targets unchanged",
			initialTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			updatedTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			expectSignal: false,
			description:  "should not signal when targets list is identical",
		},
		{
			name: "signal when target added",
			initialTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			updatedTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
				{Url: "https://test2.example", LastSeen: now},
			},
			expectSignal: true,
			description:  "should signal when new target is added",
		},
		{
			name: "signal when target removed",
			initialTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
				{Url: "https://test2.example", LastSeen: now},
			},
			updatedTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			expectSignal: true,
			description:  "should signal when target is removed",
		},
		{
			name: "signal when target becomes unhealthy",
			initialTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			updatedTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now.Add(-2 * time.Hour)}, // unhealthy
			},
			expectSignal: true,
			description:  "should signal when target LastSeen changes",
		},
		{
			name:           "signal when going from empty to targets",
			initialTargets: []checks.GlobalTarget{},
			updatedTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			expectSignal: true,
			description:  "should signal when first target is added",
		},
		{
			name: "signal when all targets removed",
			initialTargets: []checks.GlobalTarget{
				{Url: "https://test1.example", LastSeen: now},
			},
			updatedTargets: []checks.GlobalTarget{},
			expectSignal:   true,
			description:    "should signal when last target is removed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a buffered channel to receive signals
			targetsChanged := make(chan struct{}, 1)

			// Create the manager with the initial targets
			initialRemote := remotemock.New(tt.initialTargets)
			gtm := &manager{
				targets:        nil,
				interactor:     initialRemote,
				name:           "test",
				cfg:            General{UnhealthyThreshold: time.Hour, Scheme: "https"},
				metrics:        newMetrics(),
				targetsChanged: targetsChanged,
			}

			// First refresh to set initial state
			err := gtm.refreshTargets(ctx)
			if err != nil {
				t.Fatalf("Initial refreshTargets() failed: %v", err)
			}

			// Drain any signal from initial refresh
			select {
			case <-targetsChanged:
				// Initial signal expected if targets were added
			default:
				// No signal if starting with empty targets
			}

			// Create a new mock with updated targets and replace the interactor
			updatedRemote := remotemock.New(tt.updatedTargets)
			gtm.interactor = updatedRemote

			// Refresh targets again
			err = gtm.refreshTargets(ctx)
			if err != nil {
				t.Fatalf("Second refreshTargets() failed: %v", err)
			}

			// Check if we received the expected signal
			select {
			case <-targetsChanged:
				if !tt.expectSignal {
					t.Fatalf("%s: unexpected signal received", tt.description)
				}
			case <-time.After(100 * time.Millisecond):
				if tt.expectSignal {
					t.Fatalf("%s: expected signal not received", tt.description)
				}
			}
		})
	}
}

// TestManagerTargetsChangedChannelNil tests that the manager works correctly
// when the targetsChanged channel is nil (no panics, normal operation)
func TestManagerTargetsChangedChannelNil(t *testing.T) {
	ctx := context.Background()
	now := time.Now()

	targets := []checks.GlobalTarget{
		{Url: "https://test-nil-1.example", LastSeen: now},
		{Url: "https://test-nil-2.example", LastSeen: now},
	}

	interactor := remotemock.New(targets)
	gtm := &manager{
		targets:        nil,
		interactor:     interactor,
		name:           "test",
		cfg:            General{UnhealthyThreshold: time.Hour, Scheme: "https"},
		metrics:        newMetrics(),
		targetsChanged: nil, // nil channel should not cause issues
	}

	// This should not panic or cause errors
	err := gtm.refreshTargets(ctx)
	if err != nil {
		t.Fatalf("refreshTargets() with nil channel failed: %v", err)
	}

	// Verify targets were set correctly
	actualTargets := gtm.GetTargets()
	if len(actualTargets) != len(targets) {
		t.Fatalf("Expected %d targets, got %d", len(targets), len(actualTargets))
	}
}

// TestManagerTargetsChangedChannelFull tests that the manager doesn't block
// when the targetsChanged channel is full
func TestManagerTargetsChangedChannelFull(t *testing.T) {
	ctx := context.Background()
	now := time.Now()

	// Create a channel with buffer size 1 and fill it
	targetsChanged := make(chan struct{}, 1)
	targetsChanged <- struct{}{} // Fill the channel

	targets := []checks.GlobalTarget{
		{Url: "https://test-full.example", LastSeen: now},
	}

	interactor := remotemock.New(targets)
	gtm := &manager{
		targets:        nil,
		interactor:     interactor,
		name:           "test",
		cfg:            General{UnhealthyThreshold: time.Hour, Scheme: "https"},
		metrics:        newMetrics(),
		targetsChanged: targetsChanged,
	}

	// This should not block even though channel is full
	done := make(chan error, 1)
	go func() {
		done <- gtm.refreshTargets(ctx)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("refreshTargets() with full channel failed: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("refreshTargets() blocked when channel was full")
	}

	// Verify targets were set correctly
	actualTargets := gtm.GetTargets()
	if len(actualTargets) != len(targets) {
		t.Fatalf("Expected %d targets, got %d", len(targets), len(actualTargets))
	}
}
