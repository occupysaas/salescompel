package mail

import "errors"

// SendError is a transport failure. Its category is safe to log: it never
// holds an address, the host, credentials or the server's reply text.
type SendError struct{ category string }

func (e *SendError) Error() string { return "smtp: " + e.category }

// Category is the failure's loggable category, e.g. "cannot connect" or
// "recipient refused (550)".
func (e *SendError) Category() string { return e.category }

// Category returns err's loggable category, or "unknown failure" for an
// error that is not a SendError.
func Category(err error) string {
	var se *SendError
	if errors.As(err, &se) {
		return se.category
	}
	return "unknown failure"
}
