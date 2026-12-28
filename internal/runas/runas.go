// Package runas lets a worker hide its settings from the programs that it starts.
package runas

import (
	"errors"
	"fmt"
	"os/user"
	"strconv"
	"syscall"
)

// Become makes this process, which root started, one of the named user for good.
//
// What it starts from then on is that user too. A program can read the settings of
// its own user's processes under /proc, secrets included. But Linux keeps a process
// closed to its new user after it has given up being root, until it runs another
// program in its own place, which a worker never does.
func Become(name string) error {
	u, err := user.Lookup(name)
	if err != nil {
		// Neither the name nor the cause, which has it, because anything may have been
		// set by mistake.
		return errors.New("there is no such user to run as")
	}
	// Linux has only numbers here. If one were none, it would be 0 and refused.
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if uid == 0 || gid == 0 {
		return errors.New("the user to run as must not be root")
	}
	// The user last, because nobody else may change the groups.
	if err := errors.Join(syscall.Setgroups([]int{gid}), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return fmt.Errorf("run as another user, which only root can: %w", err)
	}
	return nil
}
