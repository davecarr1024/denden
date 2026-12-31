package trouble

import (
	"context"
	"fmt"
	"syscall"
	"time"
)

const (
	// diskKey is the key of the case of a disk that gets full, and the name of its
	// wait. No task can have it for a name.
	diskKey = "disk|low"
	// diskLow is how many percent of the disk must be left, or it is a case once
	// that has lasted for diskLasting. An upgrade takes up to a quarter of the disk
	// for some minutes, and gives it back.
	diskLow     = 20
	diskLasting = 30 * time.Minute
	// diskFull is how many percent must be left, or it is a case at once.
	diskFull = 10
)

// Disk returns what is wrong with the room on the disk, of which size is how large
// it is, and free how much of it a program may still use. A case that waits counts
// once it has lasted, and then holds until there is room again.
func Disk(size, free uint64) []Case {
	left := free * 100 / size // In whole percent, rounded down.
	if left >= diskLow {
		return nil
	}
	return []Case{{Key: diskKey, Title: fmt.Sprintf("Only %d%% of the disk of Den's machine is left", left),
		Waits: left >= diskFull, Phone: needsOwner(diskKey)}}
}

// room returns what is wrong with the disk that holds Root, and whether its size
// could be read.
func (s *Service) room(ctx context.Context) ([]Case, bool) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(s.Root, &disk); err != nil || disk.Blocks == 0 {
		// Without the path, and it stops nothing else.
		s.log.WarnContext(ctx, "trouble: the size of the disk could not be read")
		return nil, false
	}
	return Disk(disk.Blocks, disk.Bavail), true
}
