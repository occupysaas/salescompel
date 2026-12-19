package platform

import "salescompel/internal/flow/runlog"

// errorMail is what the run log needs to know to queue flow error emails.
// Only a sender with an EnvelopeFrom method can set their sender address.
func (s *Store) errorMail() runlog.Mail {
	if s.mailer == nil || !s.mailer.Enabled() {
		return runlog.Mail{}
	}
	m := runlog.Mail{Enabled: true}
	if e, ok := s.mailer.(interface{ EnvelopeFrom() string }); ok {
		m.EnvelopeFrom = e.EnvelopeFrom()
	}
	return m
}
