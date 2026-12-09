package records

import "context"

// LockAccountKeys takes the Account key locks for keys; see LockExternalKeys.
func (s *Tx) LockAccountKeys(ctx context.Context, keys []string) error {
	return s.LockExternalKeys(ctx, "Account", legacyKeyField, keys)
}

// NormalizeID checks id against object's key prefix and returns its 18
// character form.
func NormalizeID(p Principal, object, id string) (string, error) {
	return normalizeID(p, object, id)
}
