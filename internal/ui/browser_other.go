//go:build !windows

package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// launchWait is how long a launcher gets to fail. xdg-open and gio exit at once; a launcher still running
// after this is the browser itself, or waits for it, and counts as a success.
const launchWait = 3 * time.Second

// openBrowser opens url in the default browser without waiting for it. On Linux it tries xdg-open, then
// the commands in $BROWSER, then gio open, and fails only when none of them works.
func openBrowser(url string) error {
	if runtime.GOOS == "darwin" {
		return launch([]string{"open", url})
	}
	var errs []error
	for _, args := range launchers(url, os.Getenv("BROWSER")) {
		err := launch(args)
		if err == nil {
			return nil
		}
		errs = append(errs, err)
	}
	return fmt.Errorf("ui: open browser: %w", errors.Join(errs...))
}

// launchers lists the commands that may open url, in order of preference. browserVar is $BROWSER: a
// colon separated list of commands, each taking the address in place of %s or else as its last argument.
func launchers(url, browserVar string) [][]string {
	list := [][]string{{"xdg-open", url}}
	for entry := range strings.SplitSeq(browserVar, ":") {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		placed := false
		for i, f := range fields {
			if strings.Contains(f, "%s") {
				fields[i] = strings.ReplaceAll(f, "%s", url)
				placed = true
			}
		}
		if !placed {
			fields = append(fields, url)
		}
		list = append(list, fields)
	}
	return append(list, []string{"gio", "open", url})
}

// launch starts args[0] in its own session, so a Ctrl+C in tfsweep's terminal does not close the
// browser, and reports a failure to start or a non-zero exit within launchWait.
func launch(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }() // also reaps a launcher that outlives launchWait
	select {
	case err := <-exited:
		if err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
		return nil
	case <-time.After(launchWait):
		return nil
	}
}
