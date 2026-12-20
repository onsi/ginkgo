//go:build !unix

package interrupt_handler

import (
	"errors"
	"os"
)

func LifelineID(f *os.File) (string, error) {
	return "", errors.New("lifelines need a unix descriptor")
}

func openLifeline() *Lifeline {
	os.Unsetenv(LIFELINE_FD_ENV)
	os.Unsetenv(LIFELINE_ID_ENV)
	return nil
}
