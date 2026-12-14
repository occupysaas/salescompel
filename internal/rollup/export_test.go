package rollup

// SetBatchFault installs the batchFault seam and returns a function that
// restores the previous one.
func SetBatchFault(f func() error) (restore func()) {
	old := batchFault
	batchFault = f
	return func() { batchFault = old }
}

// SetAfterBatch installs the afterBatch seam and returns a function that
// restores the previous one.
func SetAfterBatch(f func()) (restore func()) {
	old := afterBatch
	afterBatch = f
	return func() { afterBatch = old }
}
