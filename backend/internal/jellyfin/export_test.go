package jellyfin

// pageSizeForTest sets the library page size and returns the restore func.
func pageSizeForTest(n int) func() {
	old := pageSize
	pageSize = n
	return func() { pageSize = old }
}
