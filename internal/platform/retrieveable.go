package platform

// refuseRetrieve answers a read by ID of an object whose describe says
// retrieveable false (the flow views, Plan 66, O1): no such call exists for
// it, so the read gets the answer an unknown object gets on the same routes,
// 404 NOT_FOUND "Object not found" (D33-02). Every other object passes.
func refuseRetrieve(p Principal, object string) error {
	if p.Catalog == nil {
		return nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil || o.Retrieveable == nil || *o.Retrieveable {
		return nil
	}
	return problem(404, "NOT_FOUND", "Object not found")
}
