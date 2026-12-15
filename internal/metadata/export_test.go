package metadata

// RollupsIndexed exposes, to this package's external tests, whether s
// answers RollupsOver from the index LoadSnapshot builds.
func RollupsIndexed(s Snapshot) bool { return s.rollupsIndexed }

// IndexRollups exposes indexRollups to this package's external tests.
func IndexRollups(s *Snapshot) { indexRollups(s) }
