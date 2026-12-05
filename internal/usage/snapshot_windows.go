package usage

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func replaceClaudeSnapshot(temp, path string) error {
	// A reader can briefly prevent replacement while holding the previous file open.
	for range 5 {
		err := os.Rename(temp, path)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return os.Rename(temp, path)
}
