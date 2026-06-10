package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"

	defrahttp "github.com/sourcenetwork/defradb/http"

	"github.com/edjroz/defra-control/internal/model"
)

func TestClassifyErrorNil(t *testing.T) {
	if got := ClassifyError(nil); got != model.EndpointOK {
		t.Fatalf("nil error => %v, want EndpointOK", got)
	}
}

func TestClassifyErrorConnectionRefused(t *testing.T) {
	// Use a server we start then immediately close so its port is closed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	addr := srv.URL
	srv.Close() // close to guarantee ECONNREFUSED on next dial

	c, err := defrahttp.NewClient(addr)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, callErr := c.PeerInfo(context.Background())
	if callErr == nil {
		t.Fatal("expected error talking to closed server")
	}
	if got := ClassifyError(callErr); got != model.EndpointUnreachable {
		t.Fatalf("closed server => %v, want EndpointUnreachable (err=%v)", got, callErr)
	}
}

func TestClassifyErrorContextCanceled(t *testing.T) {
	err := fmt.Errorf("wrapped: %w", context.Canceled)
	if got := ClassifyError(err); got != model.EndpointUnreachable {
		t.Fatalf("context.Canceled => %v, want EndpointUnreachable", got)
	}
}

func TestClassifyErrorSyscallConnRefused(t *testing.T) {
	err := fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)
	if got := ClassifyError(err); got != model.EndpointUnreachable {
		t.Fatalf("ECONNREFUSED => %v, want EndpointUnreachable", got)
	}
}

func TestClassifyErrorUnauthorized401(t *testing.T) {
	got := classifyForStatus(t, http.StatusUnauthorized)
	if got != model.EndpointUnauthorized {
		t.Fatalf("401 => %v, want EndpointUnauthorized", got)
	}
}

func TestClassifyErrorForbidden403(t *testing.T) {
	got := classifyForStatus(t, http.StatusForbidden)
	if got != model.EndpointUnauthorized {
		t.Fatalf("403 => %v, want EndpointUnauthorized", got)
	}
}

func TestClassifyErrorP2PDisabled503(t *testing.T) {
	got := classifyForStatus(t, http.StatusServiceUnavailable)
	if got != model.EndpointP2PDisabled {
		t.Fatalf("503 => %v, want EndpointP2PDisabled", got)
	}
}

// classifyForStatus drives a request through the defra http client against a
// fake server that returns a canned status code with the expected error JSON
// envelope, then runs ClassifyError on the resulting error.
func classifyForStatus(t *testing.T, status int) model.EndpointStatus {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		// defra http client expects {"error": "..."} bodies on non-2xx
		fmt.Fprintf(w, `{"error":"forced status %d"}`, status)
	}))
	t.Cleanup(srv.Close)

	c, err := defrahttp.NewClient(srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, callErr := c.PeerInfo(context.Background())
	if callErr == nil {
		t.Fatal("expected error from server returning non-2xx")
	}
	return ClassifyError(callErr)
}

// guard so errors.Is keeps working as expected on wrapped errors.
func TestClassifyErrorUnwrapsBeforeMatch(t *testing.T) {
	err := fmt.Errorf("outer: %w", fmt.Errorf("mid: %w", syscall.ECONNREFUSED))
	if got := ClassifyError(err); got != model.EndpointUnreachable {
		t.Fatalf("deeply wrapped ECONNREFUSED => %v, want EndpointUnreachable", got)
	}
	_ = errors.New
}
