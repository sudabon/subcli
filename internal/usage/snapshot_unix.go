//go:build !windows

package usage

import "os"

func replaceClaudeSnapshot(temp, path string) error {
	return os.Rename(temp, path)
}
