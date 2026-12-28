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
		return fmt.Errorf("find the user to run as: %w", err)
	}
	// Linux has only numbers here. If one were none, it would be 0 and refused.
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if uid == 0 || gid == 0 {
		return errors.New("the user to run as must not be root")
	}
	// The user last, because nobody else may change the groups.
	if err := errors.Join(syscall.Setgroups([]int{gid}), syscall.Setgid(gid), syscall.Setuid(uid)); err != nil {
		return fmt.Errorf("run as %s, which only root can: %w", name, err)
	}
	return nil
}
