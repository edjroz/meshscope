package remote

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/edjroz/defra-control/internal/model"
)

// ClassifyError maps the kinds of error a remote DefraDB HTTP call can produce
// to a coarse EndpointStatus the UI can render.
//
// It is intentionally string- and errors.Is-based: defradb's http client
// unwraps non-2xx response bodies into a plain error whose .Error() is just
// the {"error":"..."} message — the status code is lost in transit. So we
// match on:
//   - transport failures (net.Error, ECONNREFUSED, context cancellation)
//     → EndpointUnreachable
//   - "not authorized to perform operation" / "missing permission"
//     → EndpointUnauthorized   (defra's canonical 401/403 strings)
//   - "p2p network is disabled"
//     → EndpointP2PDisabled    (defra's canonical 503 string)
//
// Anything else stays EndpointOK; the caller can combine that with a
// successful-snapshot signal to decide whether to downgrade.
func ClassifyError(err error) model.EndpointStatus {
	if err == nil {
		return model.EndpointOK
	}
	if isUnreachable(err) {
		return model.EndpointUnreachable
	}
	msg := err.Error()
	if strings.Contains(msg, "not authorized to perform operation") ||
		strings.Contains(msg, "missing permission") {
		return model.EndpointUnauthorized
	}
	if strings.Contains(msg, "p2p network is disabled") {
		return model.EndpointP2PDisabled
	}
	return model.EndpointOK
}

func isUnreachable(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	// Fall back to a string check: some wrappers (notably stdlib http with
	// a closed connection) don't always preserve the typed sentinels.
	msg := err.Error()
	if strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "EOF") ||
		strings.Contains(msg, "connection reset") {
		return true
	}
	return false
}
