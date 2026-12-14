package mail

import "errors"

// FromEnv builds a Sender from SALESCOMPEL_SMTP_URL, SALESCOMPEL_SMTP_PASSWORD
// and SALESCOMPEL_SMTP_ENVELOPE_FROM. An unset URL gives Disabled. Errors name
// the variable, never its value.
func FromEnv(getenv func(string) string) (Sender, error) {
	raw := getenv("SALESCOMPEL_SMTP_URL")
	if raw == "" {
		return Disabled{}, nil
	}
	s, err := NewSMTP(raw, getenv("SALESCOMPEL_SMTP_PASSWORD"), getenv("SALESCOMPEL_SMTP_ENVELOPE_FROM"))
	if err != nil {
		return nil, errors.New("SALESCOMPEL_SMTP_URL is not a valid smtp:// or smtps:// URL")
	}
	return s, nil
}
