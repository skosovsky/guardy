package downstream

import "reflect"

// A scope factory can return a nil error pointer hidden in an interface.
// [errors.Is] and [errors.As] would call its methods, including Unwrap. Replace
// only that path, preserving the identity and type of each affected node.
type argsCauseError struct {
	original error
	children []error
}

func (c *argsCauseError) Error() string   { return "argument validation failed" }
func (c *argsCauseError) Unwrap() []error { return c.children }

func (c *argsCauseError) Is(target error) bool {
	if reflect.ValueOf(c.original).Comparable() && c.original == target {
		return true
	}
	if len(c.children) > 0 {
		if matcher, ok := any(c.original).(interface{ Is(error) bool }); ok {
			return matcher.Is(target)
		}
	}
	return false
}

func (c *argsCauseError) As(target any) bool {
	dst := reflect.ValueOf(target).Elem()
	src := reflect.ValueOf(c.original)
	if src.Type().AssignableTo(dst.Type()) {
		dst.Set(src)
		return true
	}
	if len(c.children) > 0 {
		if matcher, ok := any(c.original).(interface{ As(any) bool }); ok {
			return matcher.As(target)
		}
	}
	return false
}

func safeArgsCause(err error) *argsCauseError {
	v := reflect.ValueOf(err)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return &argsCauseError{original: err, children: nil}
	}
	switch e := err.(type) { //nolint:errorlint // Inspect one node at a time without traversing nil receivers.
	case interface{ Unwrap() error }:
		if child := safeArgsCause(e.Unwrap()); child != nil {
			return &argsCauseError{original: err, children: []error{child}}
		}
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		var copyOfChildren []error
		for i, child := range children {
			if safe := safeArgsCause(child); safe != nil {
				if copyOfChildren == nil {
					copyOfChildren = append([]error(nil), children...)
				}
				copyOfChildren[i] = safe
			}
		}
		if copyOfChildren != nil {
			return &argsCauseError{original: err, children: copyOfChildren}
		}
	}
	return nil
}
