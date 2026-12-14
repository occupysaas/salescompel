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
	envelopeFrom := getenv("SALESCOMPEL_SMTP_ENVELOPE_FROM")
	if envelopeFrom != "" && !bareAddress(envelopeFrom) {
		return nil, errors.New("SALESCOMPEL_SMTP_ENVELOPE_FROM is not a valid email address")
	}
	s, err := NewSMTP(raw, getenv("SALESCOMPEL_SMTP_PASSWORD"), envelopeFrom)
	if err != nil {
		return nil, errors.New("SALESCOMPEL_SMTP_URL is not a valid smtp:// or smtps:// URL")
	}
	return s, nil
}

// bareAddress reports whether v is one address with no display name, angle
// brackets or line break.
func bareAddress(v string) bool {
	p, err := parseAddr(v)
	return err == nil && p.Name == "" && p.Address == v
}
