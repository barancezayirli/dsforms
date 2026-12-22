package main

import (
	"math"
	"os"
	"syscall"
	"time"
)

// slowdown counts on one core until stop is closed, and says how many times slower than an idle computer this one was
// meanwhile. The caller does nothing else in that time but wait, since the whole process's work is taken for the count's.
func slowdown(stop <-chan struct{}) float64 {
	from, worked := time.Now(), cpuSeconds()
	for {
		select {
		case <-stop:
			return ratio(time.Since(from).Seconds(), cpuSeconds()-worked)
		default:
			for i := 0; i < 1<<16; i++ { // the counting is the point
			}
		}
	}
}

// ratio is the time that passed for each second of work done in it: 1 on an idle computer, 3 when the counting got a
// core for a third of the time.
func ratio(passed, worked float64) float64 {
	if worked <= 0 || passed <= worked {
		return 1
	}
	return passed / worked
}

// fair is what a test that took so long would have taken without the wait for a core.
func fair(took, slower float64) float64 {
	if !(slower > 1) || math.IsInf(slower, 1) {
		return took
	}
	return took / slower
}

func cpuSeconds() float64 {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		return 0
	}
	return float64(u.Utime.Sec) + float64(u.Stime.Sec) + float64(u.Utime.Usec+u.Stime.Usec)/1e6
}

// whenThere is closed once the file is there, or when whoever started this program is gone.
func whenThere(file string) <-chan struct{} {
	there := make(chan struct{})
	go func() {
		defer close(there)
		for parent := os.Getppid(); os.Getppid() == parent; time.Sleep(50 * time.Millisecond) {
			if _, err := os.Stat(file); err == nil {
				return
			}
		}
	}()
	return there
}
