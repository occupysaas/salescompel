package platform

import (
	"strconv"
	"testing"
)

func TestSyncConcurrent(t *testing.T) {
	s := newSyncShop(t)
	a := s.line(t)
	s.sync(t, s.q)
	o := s.pair(t, a)
	for i := 1; i <= 20; i++ {
		start := make(chan struct{})
		results := make(chan error, 2)
		for obj, id := range map[string]string{"QuoteLineItem": a, "OpportunityLineItem": o} {
			price := i
			if obj == "QuoteLineItem" {
				price += 20
			}
			go func() {
				<-start
				results <- updateAs(t, s.writeFixture, s.user, obj, id, numberData("UnitPrice", strconv.Itoa(price)))
			}()
		}
		close(start)
		for range 2 {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		s.pair(t, a)
		wantStored(t, s.writeFixture, "rollups", `SELECT (q.total_price=o.amount AND o.amount=l.total_price)::text FROM quotes q JOIN opportunities o ON o.tenant_id=q.tenant_id AND o.id=q.opportunity_id JOIN quote_line_items l ON l.tenant_id=q.tenant_id AND l.quote_id=q.id WHERE q.tenant_id=$1 AND q.id=$2`, s.q, "true")
	}
}
