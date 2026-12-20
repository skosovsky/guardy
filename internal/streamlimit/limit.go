// Package streamlimit identifies an admission failure before a downstream
// adapter submits the assembled response to a stream processor.
package streamlimit

// Error carries the specific limit cause across the adapter boundary.
type Error struct{ Cause error }

func (*Error) Error() string   { return "guardy: provisional response exceeds limit" }
func (e *Error) Unwrap() error { return e.Cause }
