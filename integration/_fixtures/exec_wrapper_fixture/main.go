package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
)

// usage: exec_wrapper <log file> <program> <program args...>
func main() {
	logPath, program, args := os.Args[1], os.Args[2], os.Args[3:]

	cwd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	record, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0666)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := fmt.Fprintf(record, "%s | %s\n", cwd, strings.Join(append([]string{program}, args...), " ")); err != nil {
		log.Fatal(err)
	}
	if err := record.Close(); err != nil {
		log.Fatal(err)
	}

	cmd := exec.Command(program, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		log.Fatal(err)
	}
}
