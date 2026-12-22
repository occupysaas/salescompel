package mail

import "errors"

// SendError is a transport failure. Its category is safe to log: it never
// holds an address, the host, credentials or the server's reply text.
type SendError struct {
	category  string
	uncertain bool
}

func (e *SendError) Error() string { return "smtp: " + e.category }

// Category is the failure's loggable category, e.g. "cannot connect" or
// "recipient refused (550)".
func (e *SendError) Category() string { return e.category }

// Uncertain reports whether the server may have the message all the same: it
// was sent to its end, and no reply said that it was refused.
func (e *SendError) Uncertain() bool { return e.uncertain }

// Uncertain reports whether the message of a failed send may have been
// delivered. An error that isn't a SendError, such as a panic, says nothing
// about that, so it counts as uncertain.
func Uncertain(err error) bool {
	var se *SendError
	if errors.As(err, &se) {
		return se.uncertain
	}
	return err != nil
}

// Category returns err's loggable category, or "unknown failure" for an
// error that is not a SendError.
func Category(err error) string {
	var se *SendError
	if errors.As(err, &se) {
		return se.category
	}
	return "unknown failure"
}
