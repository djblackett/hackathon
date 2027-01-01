//go:build !windows

package preview

// drawPage is the worker's platform boundary. Both backends consume the same
// bounded request and return a newly encoded Picture.
func drawPage(j job) Picture { return popplerPage(j) }
