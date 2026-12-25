// Package uiapi holds the request parsing, the field-path checks and the
// response shapes of the UI API resources (Plan 99). It needs no database
// and never imports internal/platform: the platform package calls it.
//
// Every requested field path is checked hop by hop against the caller's own
// describe before any query is built, so a hidden object or field fails the
// same way as one that does not exist, and no request text ever reaches the
// query engine as text.
package uiapi
