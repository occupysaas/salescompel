package bounce

import (
	"errors"

	"salescompel/internal/mail/pop3"
)

// FromEnv reads the bounce address and its mailbox from
// SALESCOMPEL_BOUNCE_ADDRESS, SALESCOMPEL_BOUNCE_MAILBOX_URL and
// SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD. Without them it returns the zero Base
// and nil. Errors name the variable, never its value.
func FromEnv(getenv func(string) string) (Base, *pop3.Server, error) {
	const (
		addressVar  = "SALESCOMPEL_BOUNCE_ADDRESS"
		urlVar      = "SALESCOMPEL_BOUNCE_MAILBOX_URL"
		passwordVar = "SALESCOMPEL_BOUNCE_MAILBOX_PASSWORD"
	)
	address, url, password := getenv(addressVar), getenv(urlVar), getenv(passwordVar)
	switch {
	case address == "" && url == "" && password == "":
		return Base{}, nil, nil
	case address == "":
		return Base{}, nil, errors.New(addressVar + " is missing: the bounce settings go together")
	case url == "":
		return Base{}, nil, errors.New(urlVar + " is missing: the bounce settings go together")
	}
	base, err := ParseBase(address)
	if err != nil {
		return Base{}, nil, errors.New(addressVar + " is not usable: " + err.Error())
	}
	mailbox, err := pop3.Parse(url, password)
	if err != nil {
		return Base{}, nil, errors.New(urlVar + " is not a valid pop3:// or pop3s:// URL with a user")
	}
	if !mailbox.HasPassword() {
		return Base{}, nil, errors.New(passwordVar + " is missing")
	}
	return base, mailbox, nil
}
