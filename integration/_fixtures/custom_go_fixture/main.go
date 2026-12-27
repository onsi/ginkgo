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
	line := strings.Join(args, " ")
	if name := os.Getenv("CUSTOM_GO_TRACE_ENV"); name != "" {
		line += " " + name + "=" + os.Getenv(name)
	}
	if _, err := fmt.Fprintln(trace, line); err != nil {
		log.Fatal(err)
	}
	if err := trace.Close(); err != nil {
		log.Fatal(err)
	}

	hangCommand := os.Getenv("CUSTOM_GO_HANG_COMMAND")
	if hangCommand == "" {
		hangCommand = "test"
	}
	if hangOn := os.Getenv("CUSTOM_GO_HANG_ON"); hangOn != "" && args[0] == hangCommand && strings.Contains(strings.Join(args, " "), hangOn) {
		if os.Getenv("CUSTOM_GO_HOLD_STDOUT") != "" {
			holder := exec.Command("sleep", "3600")
			holder.Stdout = os.Stdout
			if err := holder.Start(); err != nil {
				log.Fatal(err)
			}
		}
		// written aside and renamed, so a spec reading the pid file never sees it empty
		pidFile := os.Getenv("CUSTOM_GO_PID_FILE")
		if err := os.WriteFile(pidFile+".tmp", []byte(fmt.Sprint(os.Getpid())), 0666); err != nil {
			log.Fatal(err)
		}
		if err := os.Rename(pidFile+".tmp", pidFile); err != nil {
			log.Fatal(err)
		}
		if release := os.Getenv("CUSTOM_GO_HANG_UNTIL"); release != "" {
			for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				if _, err := os.Stat(release); err == nil {
					break
				}
			}
		} else {
			time.Sleep(time.Minute)
		}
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
