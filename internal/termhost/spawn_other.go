//go:build !darwin

package termhost

import "os"

// startDetached starts argv[0] with argv and env in a session of its own,
// in /, its input /dev/null and its output out.
func startDetached(argv, env []string, out *os.File) (*os.Process, error) {
	return startDetachedExec(argv, env, out)
}
