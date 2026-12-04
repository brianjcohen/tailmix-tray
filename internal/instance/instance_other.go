//go:build !unix

package instance

// Lock does nothing yet off Unix; a named mutex would go here on Windows.
func Lock() (release func(), err error) { return func() {}, nil }
