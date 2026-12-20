package guardy

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/skosovsky/guardy/internal/errtree"
)

// callbackCancellation checks for invalid error pointers and cancellation
// before callers interpret a callback failure as a domain correction.
// A wrapped cancellation from a child operation remains a fault even with a live parent.
func callbackCancellation(ctx context.Context, callbackErr error) error {
	invalid, callbackErr := errtree.Protect(callbackErr)
	if err := ctx.Err(); err != nil {
		if callbackErr != nil {
			return errors.Join(err, callbackErr)
		}
		return err
	}
	if invalid || errors.Is(callbackErr, context.Canceled) || errors.Is(callbackErr, context.DeadlineExceeded) {
		return callbackErr
	}
	return nil
}

// Keep the origin in the shared cause chain so that [errors.As] projections
// carry the same information as the full validator fault.
type checkedCancellationError struct {
	cause error
	stop  *parallelStopError
}

func (e *checkedCancellationError) Error() string { return context.Canceled.Error() }
func (e *checkedCancellationError) Unwrap() error { return e.cause }

// cancellationOnly prevents sibling cancellation from hiding an independently failed check.
func cancellationOnly(err error, stop *parallelStopError) bool {
	// A nested pipeline marks its cancellation as a fault for its own caller.
	// The category marker is not an independent failure of this sibling check.
	//nolint:errorlint // Inspect this node only; errors.As could skip independent joined causes.
	switch fault := err.(type) {
	case *ValidatorPanicError, *defaultJSONPanicError:
		// Panic is an independent failure even if its value unwraps to cancellation.
		return false
	case *ValidatorFaultError:
		return cancellationOnly(fault.policyFailure().Cause, stop)
	case *checkedCancellationError:
		return fault.stop == stop && cancellationOnly(fault.cause, stop)
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !cancellationOnly(cause, stop) {
				return false
			}
		}
		return len(joined.Unwrap()) > 0
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return cancellationOnly(wrapped.Unwrap(), stop)
	}
	// The phase only issues cancellation. A deadline belongs to a different operation.
	return errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

var (
	// ErrBlocked is returned when the pipeline result is Block (e.g. by StreamProcessor, WrapInput, WrapOutput).
	// Match with [errors.Is] against err and ErrBlocked for quick checks; use [errors.As] into [*PolicyFailure] for routing.
	ErrBlocked = errors.New("guardy: input blocked")

	// ErrRetryRequested is returned when the pipeline result is Retry; the orchestrator should retry with Feedback.
	// Match with [errors.Is] against err and ErrRetryRequested for quick checks; use [errors.As] into [*PolicyFailure] for routing.
	ErrRetryRequested = errors.New("guardy: retry requested")

	// ErrValidatorFailed is returned when a validator returns a system error.
	// Use [errors.As] into [*PolicyFailure] for the canonical system-fault decision.
	ErrValidatorFailed = errors.New("guardy: validator failed")
)

// BlockError carries a terminal policy failure from WrapInput or WrapOutput.
type BlockError struct {
	Message string
	Failure PolicyFailure
	report  Report
}

// Error implements error.
func (e *BlockError) Error() string {
	if e == nil {
		return ErrBlocked.Error()
	}
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", ErrBlocked.Error(), e.Message)
	}
	return ErrBlocked.Error()
}

// Is identifies a denial even when a caller supplied a custom cause.
func (*BlockError) Is(target error) bool { return target == ErrBlocked }

// Unwrap preserves the diagnostic cause or falls back to ErrBlocked.
func (e *BlockError) Unwrap() error {
	if e != nil && e.Failure.Cause != nil {
		return e.Failure.Cause
	}
	return ErrBlocked
}

// As exposes the canonical policy failure contract.
func (e *BlockError) As(target any) bool {
	if e == nil {
		return false
	}
	return asPolicyFailure(target, &e.Failure)
}

// ReportSnapshot returns a validator report snapshot for telemetry.
func (e *BlockError) ReportSnapshot() Report {
	if e == nil {
		return Report{}
	}
	return e.report
}

// RetryError carries a retryable policy failure from WrapInput, WrapOutput, or typed argument validation.
type RetryError struct {
	Feedback string
	Failure  PolicyFailure
	report   Report
}

// Error implements error without exposing correction feedback.
func (e *RetryError) Error() string {
	return ErrRetryRequested.Error()
}

// Is identifies a retry even when a caller supplied a custom cause.
func (*RetryError) Is(target error) bool { return target == ErrRetryRequested }

// Unwrap preserves the diagnostic cause or falls back to ErrRetryRequested.
func (e *RetryError) Unwrap() error {
	if e != nil && e.Failure.Cause != nil {
		return e.Failure.Cause
	}
	return ErrRetryRequested
}

// As exposes the canonical policy failure contract.
func (e *RetryError) As(target any) bool {
	if e == nil {
		return false
	}
	return asPolicyFailure(target, &e.Failure)
}

// ReportSnapshot returns a validator report snapshot for telemetry.
func (e *RetryError) ReportSnapshot() Report {
	if e == nil {
		return Report{}
	}
	return e.report
}

// ValidatorFaultError carries system-fault metadata when a validator or pipeline infrastructure fails.
type ValidatorFaultError struct {
	Cause   error
	Failure PolicyFailure
	report  Report
}

// Error implements error without exposing diagnostic cause text.
func (e *ValidatorFaultError) Error() string {
	return ErrValidatorFailed.Error()
}

// Unwrap preserves both the fault category and its original typed cause.
func (e *ValidatorFaultError) Unwrap() error {
	if e == nil {
		return ErrValidatorFailed
	}
	return errors.Join(ErrValidatorFailed, e.policyFailure().Cause)
}

// As exposes the canonical policy failure contract.
func (e *ValidatorFaultError) As(target any) bool {
	if e == nil {
		return false
	}
	return asPolicyFailure(target, e.policyFailure())
}

// Constructors set both fields to the same cause. Hand-built faults can
// populate either field or supply distinct errors. Never mutate a shared fault.
func (e *ValidatorFaultError) policyFailure() *PolicyFailure {
	direct := reflect.ValueOf(e.Cause)
	if e.Cause == nil || (direct.Comparable() && direct.Equal(reflect.ValueOf(e.Failure.Cause))) {
		return &e.Failure
	}
	failure := e.Failure
	failure.Cause = e.Cause
	if e.Failure.Cause != nil {
		failure.Cause = errors.Join(e.Cause, e.Failure.Cause)
	}
	return &failure
}

// ReportSnapshot returns a validator report snapshot for telemetry.
func (e *ValidatorFaultError) ReportSnapshot() Report {
	if e == nil {
		return Report{}
	}
	return e.report
}

func asPolicyFailure(target any, failure *PolicyFailure) bool {
	pf, ok := target.(**PolicyFailure)
	if !ok {
		return false
	}
	*pf = failure
	return true
}

func blockErrorFromReport(rep *Report) error {
	if rep == nil {
		return ErrBlocked
	}
	normalized := normalizeReport(rep)
	cloned := &normalized
	return &BlockError{
		Message: cloned.PublicMessage(),
		Failure: *policyFailureFromReport(cloned, ErrBlocked),
		report:  *cloned,
	}
}

// errorFromDecision maps a pipeline decision to BlockError, RetryError, or nil (pass/redact).
// Control flow uses Disposition, not Action.
func errorFromDecision(rep *Report) error {
	if rep == nil {
		return blockErrorFromReport(rep)
	}
	if rep.IsSystemFault() {
		cloned := rep.Clone()
		return &ValidatorFaultError{
			Cause:   ErrValidatorFailed,
			Failure: *policyFailureFromReport(cloned, ErrValidatorFailed),
			report:  *cloned,
		}
	}
	if rep.IsRetryableCorrection() {
		return retryErrorFromReport(rep)
	}
	if rep.IsTerminalDeny() {
		return blockErrorFromReport(rep)
	}
	if rep.Action == ActionPass || rep.Action == ActionRedact {
		return nil
	}
	return fmt.Errorf(
		"%w: unsupported pipeline action %s",
		ErrValidatorFailed,
		rep.Action.String(),
	)
}

// A join may contain a correction before an independent fault. Inspect each
// branch, retaining only the disposition and payload kind for the outer report.
func nestedDecision(err error) Decision {
	var result Decision
	if err == nil {
		return result
	}
	if _, panicked := any(err).(*ValidatorPanicError); panicked {
		result.Disposition = DispositionSystemFault
	}
	if evidence, ok := any(err).(*CompletedObservationsError); ok {
		mergeNestedDecision(&result, DecisionFromReport(evidence.completed))
	}
	policy, found := any(err).(*PolicyFailure)
	if !found {
		if matcher, ok := any(err).(interface{ As(any) bool }); ok {
			found = matcher.As(&policy)
		}
	}
	if found && policy != nil {
		mergeNestedDecision(&result, policy.Decision)
	}
	switch e := err.(type) { //nolint:errorlint // Walk each branch individually.
	case interface{ Unwrap() []error }:
		for _, child := range e.Unwrap() {
			mergeNestedDecision(&result, nestedDecision(child))
		}
	case interface{ Unwrap() error }:
		mergeNestedDecision(&result, nestedDecision(e.Unwrap()))
	}
	return result
}

func mergeNestedDecision(result *Decision, child Decision) {
	if payloadKindPriority(child.PayloadKind) > payloadKindPriority(result.PayloadKind) {
		result.PayloadKind = child.PayloadKind
	}
	switch {
	case child.IsSystemFault():
		result.Action, result.Disposition = ActionPass, DispositionSystemFault
	case child.IsTerminal() && !result.IsSystemFault():
		result.Action, result.Disposition = ActionBlock, DispositionTerminalDeny
	case child.IsRetryable() && result.Disposition == DispositionNone:
		result.Action, result.Disposition = ActionRetry, DispositionRetryableCorrection
	}
}

func validatorFaultReport(cause error) Report {
	reason := "validator failed"
	if cause != nil {
		reason = cause.Error()
	}
	return Report{
		Validator:   "pipeline",
		Code:        CodeValidatorFailed,
		Reason:      reason,
		Disposition: DispositionSystemFault,
		PayloadKind: nestedDecision(cause).PayloadKind,
	}
}

func validatorFaultError(ctx context.Context, cause error) error {
	report := validatorFaultReport(cause)
	return validatorFaultErrorFromReport(ctx, &report, cause)
}

func validatorFaultErrorFromReport(ctx context.Context, report *Report, cause error) error {
	if errors.Is(cause, context.Canceled) {
		cause = &checkedCancellationError{cause: cause, stop: phaseStop(ctx)}
	}
	normalized := normalizeReport(report)
	return &ValidatorFaultError{
		Cause:   cause,
		Failure: *policyFailureFromReport(&normalized, causeOrDefault(cause, ErrValidatorFailed)),
		report:  normalized,
	}
}

func retryErrorFromReport(rep *Report) error {
	return retryErrorWithCause(rep, nil)
}

func retryErrorWithCause(rep *Report, cause error) error {
	diagnostic := ErrRetryRequested
	if cause != nil {
		diagnostic = errors.Join(ErrRetryRequested, cause)
	}
	normalized := normalizeReport(rep)
	cloned := &normalized
	return &RetryError{
		Feedback: cloned.OrchestratorMessage(),
		Failure:  *policyFailureFromReport(cloned, diagnostic),
		report:   *cloned,
	}
}

func causeOrDefault(cause error, fallback error) error {
	if cause != nil {
		return cause
	}
	return fallback
}
