package schedule

import "testing"

// A cutover rehearsal's flows must not run (Plan 85).
func TestSchedulerSkipsRehearsal(t *testing.T) {
	f := probe(t, timed, taskStep)
	f.seed("one")
	f.sql("UPDATE public.tenants SET rehearsal=true WHERE id=$1")
	f.turn(false)
	f.count("pending", 1)
	f.sql("UPDATE public.tenants SET rehearsal=false WHERE id=$1")
	f.turn(true)
}
