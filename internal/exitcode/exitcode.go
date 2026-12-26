// Package exitcode defines stable process exit codes and error wrappers for kf.
package exitcode

import "errors"

const (
	OK          = 0
	General     = 1
	Usage       = 2
	Ambiguous   = 3
	Canceled    = 4
	Unsupported = 5
)

// CodedError carries a specific process exit code alongside an error message.
type CodedError struct {
	Code int
	Err  error
}

func (e *CodedError) Error() string {
	if e == nil || e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *CodedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Wrap attaches a stable exit code to err. Returns nil when err is nil.
func Wrap(code int, err error) error {
	if err == nil {
		return nil
	}
	return &CodedError{Code: code, Err: err}
}

// CodeOf resolves the process exit code for err.
func CodeOf(err error) int {
	if err == nil {
		return OK
	}
	var coded *CodedError
	if errors.As(err, &coded) && coded.Code != 0 {
		return coded.Code
	}
	return General
}
