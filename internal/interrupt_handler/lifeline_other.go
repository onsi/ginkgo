//go:build !unix

package interrupt_handler

import (
	"errors"
	"os"
)

func LifelineID(f *os.File) (string, error) {
	return "", errors.New("lifelines need a unix descriptor")
}

func claimLifeline() (int, string, bool) {
	os.Unsetenv(LIFELINE_FD_ENV)
	os.Unsetenv(LIFELINE_ID_ENV)
	return -1, "", false
}

func followDescriptor(fd int, id string) *Lifeline {
	return nil
}
