package ownprocess

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
)

// No t.Cleanup runs where these tests are killed or run out of their time, and the programs they
// started would go on for ever. So a shell beside them waits for their end, which it sees by a
// pipe that ends with them, however they end. It has no need of a program that looks after
// itself: that may be a released one, or be halted by SIGSTOP.

// endsThem reads which programs have begun and which are over, and ends at its end of the pipe
// those that are not. What is sent to all processes of a terminal is not for it.
const endsThem = `trap '' INT TERM HUP QUIT
all=" "
while read -r what pid; do
	case $what in
	begun) all="$all$pid " ;;
	over) all="${all%%" $pid "*} ${all#*" $pid "}" ;;
	esac
done
[ "$all" = " " ] || kill -KILL $all`

// beside is this side of the pipe. It is closed by nobody, but by the end of this process.
var beside struct {
	once sync.Once
	pipe *os.File
	err  error
}

// EndsWithUs has a program that was started end when the process of these tests does, if it is
// still there then. over is to be called once it has ended by itself: its number may be another's
// after that.
func EndsWithUs(pid int) (over func(), err error) {
	beside.once.Do(func() {
		var its *os.File
		if its, beside.pipe, beside.err = os.Pipe(); beside.err != nil {
			return
		}
		defer its.Close()
		shell := exec.Command("/bin/sh", "-c", endsThem)
		// Nothing else of ours, or whoever reads what these tests say would wait for it too.
		shell.Stdin, shell.Dir = its, "/"
		beside.err = shell.Start()
	})
	if beside.err != nil {
		return nil, fmt.Errorf("the shell that ends what was started: %w", beside.err)
	}
	say := func(what string) error {
		_, err := beside.pipe.WriteString(fmt.Sprintln(what, pid)) // one short write is never mixed with another
		return err
	}
	if err := say("begun"); err != nil {
		return nil, fmt.Errorf("the shell that ends what was started: %w", err)
	}
	return sync.OnceFunc(func() { _ = say("over") }), nil
}

// Start is cmd.Start for a program that ends with us.
func Start(cmd *exec.Cmd) (over func(), err error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if over, err = EndsWithUs(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	return over, err
}
