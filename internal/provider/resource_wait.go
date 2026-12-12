package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// sdkWaitOptions returns WaitOption values for SDK WaitUntilReady calls calibrated
// to the given timeout. The SDK uses a fixed 10s base delay and defaults to only
// 60 retries (= 10 min), which exhausts before a longer timeout fires. This helper
// sets retries = timeout/10s + 1 so the context deadline always fires first,
// returning context.DeadlineExceeded (recognised by IsWaitTimeout) instead of the
// opaque "after N retries: <nil>" error.
func sdkWaitOptions(timeout time.Duration) []aruba.WaitOption {
	const sdkBaseDelay = 10 * time.Second
	retries := int(timeout/sdkBaseDelay) + 1
	return []aruba.WaitOption{
		aruba.WithTimeout(timeout),
		aruba.WithRetries(retries),
	}
}

// ErrWaitTimeout is returned by WaitForResourceActive or WaitForResourceDeleted
// when the resource does not reach the expected state within the configured
// timeout. Using a typed error lets callers distinguish a timeout (recoverable)
// from a hard failure.
type ErrWaitTimeout struct {
	ResourceType string
	ResourceID   string
	Timeout      time.Duration
	// Operation describes what the resource was waiting to do, e.g. "become active" or "be deleted".
	Operation string
}

func (e *ErrWaitTimeout) Error() string {
	op := e.Operation
	if op == "" {
		op = "become active"
	}
	return fmt.Sprintf("timeout waiting for %s %s to %s (timeout: %v)", e.ResourceType, e.ResourceID, op, e.Timeout)
}

// IsWaitTimeout reports whether err represents a provisioning timeout.
// It recognises both the provider's own *ErrWaitTimeout and context.DeadlineExceeded,
// which is what the SDK's WaitUntilReady returns when its internal context fires.
func IsWaitTimeout(err error) bool {
	var t *ErrWaitTimeout
	if errors.As(err, &t) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

// IsCreatingState reports whether a resource status string indicates the resource
// is still being provisioned. Read() uses this to resume WaitForResourceActive
// after a Create timeout saved partial state.
func IsCreatingState(status string) bool {
	switch status {
	case "InCreation", "Creating", "Pending", "Provisioning":
		return true
	}
	return false
}

// isFailedState returns true for terminal failure states from which the resource
// will never recover on its own.
func isFailedState(state string) bool {
	switch state {
	case "Failed", "Error", "Errored", "Faulted":
		return true
	}
	return false
}

// ReportWaitResult translates a WaitForResourceActive error into Terraform
// diagnostics. A timeout produces a Warning so the resource is NOT tainted and
// the next terraform apply will reconcile via Read. Any other error (including
// a terminal failure state) produces an Error.
func ReportWaitResult(diags *diag.Diagnostics, err error, resourceType, resourceID string) {
	if IsWaitTimeout(err) {
		diags.AddWarning(
			"Resource Provisioning In Progress",
			fmt.Sprintf("%s %q was created but did not become active within the timeout. "+
				"Run terraform apply again to reconcile. (%s)", resourceType, resourceID, err),
		)
	} else {
		diags.AddError("Resource Provisioning Failed", err.Error())
	}
}

// ResourceStateChecker is a function that checks the current state of a resource.
// Returns the state string and an error if the check failed.
type ResourceStateChecker func(ctx context.Context) (string, error)

// WaitForResourceActive waits for a resource to reach an active/ready state.
// It polls the resource status until it's not in a transitional state.
func WaitForResourceActive(ctx context.Context, checker ResourceStateChecker, resourceType, resourceID string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(waitForActivePollInterval)
	defer ticker.Stop()

	tflog.Info(ctx, fmt.Sprintf("Waiting for %s %s to become active", resourceType, resourceID))

	hasSeenResource := false
	consecutiveErrors := 0
	rateLimitAttempts := 0

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting for %s %s", resourceType, resourceID)
		case <-ticker.C:
			if time.Now().After(deadline) {
				return &ErrWaitTimeout{ResourceType: resourceType, ResourceID: resourceID, Timeout: timeout, Operation: "become active"}
			}

			state, err := checker(ctx)
			if err != nil {
				if IsAuthError(err) || (IsNotFound(err) && hasSeenResource) {
					return fmt.Errorf("permanent error checking %s %s status: %w", resourceType, resourceID, err)
				}
				if IsRateLimited(err) {
					// 429 uses its own backoff schedule and is isolated from the
					// consecutive-error budget: reset consecutiveErrors so a rate-limit
					// spike interleaved with unrelated transient errors cannot fail-fast
					// the loop with a non-consecutive count.
					consecutiveErrors = 0
					rateLimitAttempts++
					sleepShift := rateLimitAttempts - 1
					if sleepShift > 5 {
						sleepShift = 5
					}
					waitTime := time.Duration(1<<sleepShift) * time.Second
					if waitTime > 30*time.Second {
						waitTime = 30 * time.Second
					}
					tflog.Warn(ctx, fmt.Sprintf("Rate limited checking %s %s status (attempt %d). Backing off for %v", resourceType, resourceID, rateLimitAttempts, waitTime))
					select {
					case <-ctx.Done():
						return fmt.Errorf("context cancelled during rate limit backoff for %s %s", resourceType, resourceID)
					case <-time.After(waitTime):
					}
					continue
				}
				consecutiveErrors++
				tflog.Warn(ctx, fmt.Sprintf("Error checking %s %s status (attempt %d): %v", resourceType, resourceID, consecutiveErrors, err))
				if consecutiveErrors >= 3 {
					return fmt.Errorf("giving up waiting for %s %s after %d consecutive check errors: %w", resourceType, resourceID, consecutiveErrors, err)
				}
				continue
			}

			consecutiveErrors = 0
			rateLimitAttempts = 0
			if state != "" {
				hasSeenResource = true
			}

			// Check if resource reached a terminal failure state.
			if isFailedState(state) {
				return fmt.Errorf("resource reached failed state: %s", state)
			}

			// Check if resource is in a ready state
			if isReadyState(state) {
				tflog.Info(ctx, fmt.Sprintf("%s %s is now active (state: %s)", resourceType, resourceID, state))
				return nil
			}

			tflog.Debug(ctx, fmt.Sprintf("%s %s is still in state: %s, waiting...", resourceType, resourceID, state))
		}
	}
}

// isReadyState checks if a resource state indicates it's ready to be used.
// Resources in "InCreation", "Creating", "Updating", or "Deleting" states are not ready.
func isReadyState(state string) bool {
	transitionalStates := []string{
		"InCreation",
		"Creating",
		"Updating",
		"Deleting",
		"Pending",
		"Provisioning",
	}

	for _, ts := range transitionalStates {
		if state == ts {
			return false
		}
	}

	// If not in a transitional state, consider it ready.
	// Common ready states: "Active", "NotUsed", "InUse", "Used", "Stopped", "Running", etc.
	return true
}

// ResourceDeletedChecker reports whether a resource has been fully deleted.
// Returns (true, nil) when confirmed gone (404 or equivalent).
// Returns (false, nil) when the resource still exists — keep polling.
// Returns (false, err) on unexpected errors.
type ResourceDeletedChecker func(ctx context.Context) (deleted bool, err error)

// waitForDeletedPollInterval is the interval between deletion checks.
// Overridable in tests so the polling loop does not force 10s waits.
var waitForDeletedPollInterval = 10 * time.Second

// waitForActivePollInterval is the interval between active-state checks.
// Overridable in tests so the polling loop does not force 5s waits.
var waitForActivePollInterval = 5 * time.Second

// deleteRetryBaseWait is the base per-attempt delay in DeleteResourceWithRetry.
// Overridable in tests to avoid multi-second waits between retry attempts.
var deleteRetryBaseWait = 5 * time.Second

// WaitForResourceDeleted polls until the resource is confirmed deleted (checker returns true)
// or the timeout elapses. Up to 3 consecutive checker errors are tolerated before giving up,
// mirroring the behaviour of WaitForResourceActive.
//
// An immediate check is performed before the first ticker tick so that resources
// already gone at call time are detected without the 10 s polling delay.
func WaitForResourceDeleted(ctx context.Context, checker ResourceDeletedChecker, resourceType, resourceID string, timeout time.Duration) error {
	tflog.Info(ctx, "waiting for resource deletion", map[string]interface{}{
		"resource_type": resourceType,
		"resource_id":   resourceID,
		"timeout":       timeout.String(),
	})

	consecutiveErrors := 0
	checkDeletion := func() (bool, error) {
		deleted, err := checker(ctx)
		if err != nil {
			consecutiveErrors++
			tflog.Warn(ctx, "deletion check error", map[string]interface{}{
				"resource_type":      resourceType,
				"resource_id":        resourceID,
				"consecutive_errors": consecutiveErrors,
				"error":              err.Error(),
			})
			if consecutiveErrors >= 3 {
				return false, fmt.Errorf("giving up waiting for %s %s deletion after %d consecutive check errors: %w", resourceType, resourceID, consecutiveErrors, err)
			}
			return false, nil
		}
		consecutiveErrors = 0
		if deleted {
			tflog.Info(ctx, "resource confirmed deleted", map[string]interface{}{
				"resource_type": resourceType,
				"resource_id":   resourceID,
			})
			return true, nil
		}
		tflog.Debug(ctx, "resource still exists, waiting for deletion", map[string]interface{}{
			"resource_type": resourceType,
			"resource_id":   resourceID,
		})
		return false, nil
	}

	// Immediate check — returns promptly if already gone.
	// A single transient error on this first call does NOT abort; fall through
	// to the ticker loop where the 3-consecutive-error tolerance applies.
	if deleted, err := checkDeletion(); err == nil && deleted {
		return nil
	}

	ticker := time.NewTicker(waitForDeletedPollInterval)
	defer ticker.Stop()

	timeoutTimer := time.NewTimer(timeout)
	defer timeoutTimer.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting for %s %s deletion", resourceType, resourceID)
		case <-timeoutTimer.C:
			return &ErrWaitTimeout{ResourceType: resourceType, ResourceID: resourceID, Timeout: timeout, Operation: "be deleted"}
		case <-ticker.C:
			deleted, err := checkDeletion()
			if err != nil {
				return err
			}
			if deleted {
				return nil
			}
		}
	}
}

// CreateWithTransientRetry calls createFunc and retries automatically whenever it
// returns an ErrorIsRetryableCreate error (e.g. HTTP 400 with category "transient",
// HTTP 429, or a transport failure).
// This handles the case where a child resource is created while its parent is
// still provisioning: the API returns a transient 400 until the parent is active.
// An optional existsChecker can be supplied to check if the resource was already
// created by a previous POST attempt before retrying.
func CreateWithTransientRetry(
	ctx context.Context,
	createFunc func() error,
	resourceType, resourceID string,
	timeout time.Duration,
	existsChecker ...ResourceStateChecker,
) error {
	deadline := time.Now().Add(timeout)
	maxRetryInterval := 30 * time.Second
	attempt := 0

	tflog.Info(ctx, "creating resource (with transient retry)", map[string]interface{}{
		"resource_type": resourceType,
		"resource_id":   resourceID,
		"timeout":       timeout.String(),
	})

	for {
		attempt++
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while creating %s %s", resourceType, resourceID)
		default:
		}

		err := createFunc()
		if err == nil {
			return nil
		}
		// Retry transient 4xx (dependency not ready), 429 (rate limited) and pure
		// transport failures (EOF / connection reset — StatusCode == 0 means the
		// server never processed the request so retrying the POST is safe).
		if !ErrorIsRetryableCreate(err) {
			return err
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timeout waiting to create %s %s after %d transient failures (timeout: %v): %w",
				resourceType, resourceID, attempt, timeout, err)
		}

		// After a transport-level failure (StatusCode == 0, e.g. EOF or connection
		// reset) the server MAY have processed the POST before the response was
		// lost, so a naive retry would create a duplicate resource. Consult
		// existsChecker before retrying. Transient 4xx errors mean the server
		// explicitly rejected the request — no duplicate is possible, skip the check.
		if ErrorIsTransportFailure(err) && len(existsChecker) > 0 && existsChecker[0] != nil {
			if state, chkErr := existsChecker[0](ctx); chkErr == nil && state != "" {
				tflog.Info(ctx, "resource confirmed created on pre-retry GET check — skipping POST retry", map[string]interface{}{
					"resource_type": resourceType,
					"resource_id":   resourceID,
					"state":         state,
				})
				return nil
			}
		}

		waitTime := time.Duration(5*attempt) * time.Second
		if waitTime > maxRetryInterval {
			waitTime = maxRetryInterval
		}
		tflog.Info(ctx, "transient error creating resource, retrying", map[string]interface{}{
			"resource_type": resourceType,
			"resource_id":   resourceID,
			"attempt":       attempt,
			"retry_in":      waitTime.String(),
			"error":         err.Error(),
		})

		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting to retry create %s %s", resourceType, resourceID)
		case <-time.After(waitTime):
		}
	}
}

// minRemainingTimeout is the floor applied by remainingTimeout so that
// WaitForResourceDeleted always has enough budget to run at least the
// initial immediate check, even when DeleteResourceWithRetry has exhausted
// nearly all of the ResourceTimeout budget through retries.
const minRemainingTimeout = 10 * time.Second

// remainingTimeout returns how much of the original timeout budget is left
// since start, floored at minRemainingTimeout. Pass this as the timeout to
// WaitForResourceDeleted so that DeleteResourceWithRetry and WaitForResourceDeleted
// share a single overall budget instead of each consuming the full ResourceTimeout.
func remainingTimeout(start time.Time, total time.Duration) time.Duration {
	r := total - time.Since(start)
	if r < minRemainingTimeout {
		return minRemainingTimeout
	}
	return r
}

// DeleteResourceWithRetry attempts to delete a resource with retry logic.
// deleteFunc must return nil on success, NewTransportError on network failure, or
// CheckResponse on API failure. A 404 response is treated as success (already deleted).
// Retries use exponential backoff up to 30 s between attempts.
//
// An optional existsChecker (same type as ResourceDeletedChecker) can be
// provided as the last argument. When present, it is called via GET before
// each retry so that a resource already deleted by the API (e.g. returns 400
// on a second DELETE but 404 on GET) is recognised as gone immediately.
func DeleteResourceWithRetry(
	ctx context.Context,
	deleteFunc func() error,
	resourceType, resourceID string,
	timeout time.Duration,
	existsChecker ...ResourceDeletedChecker,
) error {
	deadline := time.Now().Add(timeout)
	maxRetryInterval := 30 * time.Second
	attempt := 0

	tflog.Info(ctx, fmt.Sprintf("Attempting to delete %s %s", resourceType, resourceID))

	for {
		attempt++
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while deleting %s %s", resourceType, resourceID)
		default:
			if time.Now().After(deadline) {
				return fmt.Errorf("timeout waiting to delete %s %s (timeout: %v, attempts: %d)", resourceType, resourceID, timeout, attempt)
			}

			err := deleteFunc()
			if err == nil {
				tflog.Info(ctx, fmt.Sprintf("Successfully deleted %s %s", resourceType, resourceID))
				return nil
			}
			if IsNotFound(err) {
				tflog.Info(ctx, fmt.Sprintf("%s %s already deleted (404)", resourceType, resourceID))
				return nil
			}
			// Semantic errors are usually permanent (field validation failures such as
			// "cannot delete default VPC"). Exception: the API also returns a semantic
			// 400 with fieldName="Status" when the resource is in a transitional state
			// (e.g. "Updating") that prevents deletion — this resolves on its own.
			// When an existsChecker is available, fall through so the checker block
			// below can either confirm the resource is gone (return nil) or confirm it
			// still exists (retry). Without a checker we cannot distinguish transient
			// from permanent, so fail immediately.
			if ErrorIsSemantic(err) {
				if len(existsChecker) == 0 || existsChecker[0] == nil {
					return err
				}
				tflog.Info(ctx, fmt.Sprintf(
					"%s %s: semantic delete error, checking resource state (attempt %d): %s",
					resourceType, resourceID, attempt, err))
			}

			// Before waiting and retrying, check if the resource is already gone
			// via GET. This handles:
			//   • APIs that return 400 on a second DELETE of an already-deleted
			//     resource instead of 404.
			//   • Semantic-400 due to transitional state: if the resource is gone we
			//     return nil; if it still exists we fall through to retry.
			if len(existsChecker) > 0 && existsChecker[0] != nil {
				if deleted, _ := existsChecker[0](ctx); deleted {
					tflog.Info(ctx, fmt.Sprintf("%s %s confirmed gone via GET — treating as deleted", resourceType, resourceID))
					return nil
				}
			}

			tflog.Info(ctx, fmt.Sprintf("%s %s deletion failed: %s. Retrying (attempt %d)...", resourceType, resourceID, err, attempt))

			waitTime := deleteRetryBaseWait * time.Duration(attempt)
			if waitTime > maxRetryInterval {
				waitTime = maxRetryInterval
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("context cancelled while waiting to delete %s %s", resourceType, resourceID)
			case <-time.After(waitTime):
			}
		}
	}
}
