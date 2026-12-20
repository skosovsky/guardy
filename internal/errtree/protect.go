// Package errtree protects callback error chains containing nil pointers.
package errtree

import "reflect"

// A callback can return a nil error pointer hidden in an interface.
// [errors.Is] and [errors.As] would call its methods, including Unwrap. Replace
// only that path, preserving the identity and type of each affected node.
type protected struct {
	original error
	children []error
}

func (c *protected) Error() string   { return "callback failed" }
func (c *protected) Unwrap() []error { return c.children }

func (c *protected) Is(target error) bool {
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

func (c *protected) As(target any) bool {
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

func protect(err error) *protected {
	v := reflect.ValueOf(err)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return &protected{original: err, children: nil}
	}
	switch e := err.(type) { //nolint:errorlint // Inspect one node at a time without traversing nil receivers.
	case *protected:
		return e
	case interface{ Unwrap() error }:
		if child := protect(e.Unwrap()); child != nil {
			return &protected{original: err, children: []error{child}}
		}
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		var copyOfChildren []error
		for i, child := range children {
			if safe := protect(child); safe != nil {
				if copyOfChildren == nil {
					copyOfChildren = append([]error(nil), children...)
				}
				copyOfChildren[i] = safe
			}
		}
		if copyOfChildren != nil {
			return &protected{original: err, children: copyOfChildren}
		}
	}
	return nil
}

// Protect replaces paths through nil error pointers and reports if any were found.
func Protect(err error) (bool, error) {
	if safe := protect(err); safe != nil {
		return true, safe
	}
	return false, err
}

// Original returns the node itself for local type inspection, without walking its children.
func Original(err error) error {
	if node, ok := any(err).(*protected); ok {
		return node.original
	}
	return err
}
