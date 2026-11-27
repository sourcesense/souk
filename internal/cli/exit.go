package cli

import "fmt"

// Exit codes are a single contract shared by every command (SPEC section 7).
const (
	ExitOK        = 0 // ok
	ExitOutOfSync = 1 // out of sync / doctor errors
	ExitConfig    = 2 // configuration or invocation error
	ExitNetwork   = 3 // network / resolution error
	ExitConflict  = 4 // conflict needing a human
)

// Error carries the exit code and the diagnostic code a failure should report.
type Error struct {
	Code     int
	DiagCode string
	Message  string
}

func (e *Error) Error() string { return e.Message }

func errf(code int, diagCode string, format string, args ...any) *Error {
	return &Error{Code: code, DiagCode: diagCode, Message: fmt.Sprintf(format, args...)}
}

// codeOf maps any error to an exit code; anything unclassified is a config error.
func codeOf(err error) int {
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return ExitConfig
}

func diagOf(err error) Diagnostic {
	d := Diagnostic{Level: LevelError, Code: "internal", Message: err.Error()}
	if e, ok := err.(*Error); ok {
		d.Code = e.DiagCode
	}
	return d
}
