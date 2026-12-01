//go:build windows

package sessions

// canWriteDir: the Windows sandbox has no mount points to create; every
// registered place is passed on (dirwrite_unix.go).
var canWriteDir = func(string) bool { return true }
