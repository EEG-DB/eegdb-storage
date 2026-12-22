// Package errdefs defines transport-independent error categories shared by
// EEGDB's storage, application, and protocol layers.
package errdefs

import (
	"errors"
	"fmt"
)

var (
	ErrClosed          = errors.New("eegdb storage is closed")
	ErrNotFound        = errors.New("not found")
	ErrAlreadyExists   = errors.New("already exists")
	ErrConflict        = errors.New("conflict")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrBusy            = errors.New("busy")
	ErrLimitExceeded   = errors.New("limit exceeded")
)

func NotFound(resource, id string) error {
	return fmt.Errorf("%w: %s %q", ErrNotFound, resource, id)
}

func AlreadyExists(resource, id string) error {
	return fmt.Errorf("%w: %s %q", ErrAlreadyExists, resource, id)
}

func InvalidArgument(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, message)
}

func Conflict(message string) error {
	return fmt.Errorf("%w: %s", ErrConflict, message)
}

func Busy(message string) error {
	return fmt.Errorf("%w: %s", ErrBusy, message)
}

func LimitExceeded(message string) error {
	return fmt.Errorf("%w: %s", ErrLimitExceeded, message)
}
