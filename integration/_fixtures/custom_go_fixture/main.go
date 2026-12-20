package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	invocations := os.Getenv("CUSTOM_GO_INVOCATIONS")
	if invocations == "" {
		invocations = "invocations"
	}
	trace, err := os.OpenFile(invocations, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0666)
	if err != nil {
		log.Fatal(err)
	}
	args := os.Args[1:]
	if _, err := fmt.Fprintln(trace, strings.Join(args, " ")); err != nil {
		log.Fatal(err)
	}
	if err := trace.Close(); err != nil {
		log.Fatal(err)
	}

	packages := 0
	for _, arg := range args {
		if strings.HasPrefix(arg, "./") {
			packages++
		}
	}
	if pidFile := os.Getenv("CUSTOM_GO_HANG_ON_BATCH"); pidFile != "" && args[0] == "test" && packages > 1 {
		if err := os.WriteFile(pidFile, []byte(fmt.Sprint(os.Getpid())), 0666); err != nil {
			log.Fatal(err)
		}
		time.Sleep(time.Minute)
	}

	goBinary := os.Getenv("CUSTOM_GO_REAL")
	if goBinary == "" {
		goBinary = "go"
	}
	cmd := exec.Command(goBinary, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatal(err)
	}
}
