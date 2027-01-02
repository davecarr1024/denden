package scheduler

import "crypto/sha256"

// A value larger than pieceAbove is stored as pieces of smallest to largest
// bytes, about 20 KB on average. Records say which pieces they hold, so other
// numbers would only store equal parts twice.
const (
	pieceAbove    = 16 << 10
	smallestPiece = 4 << 10
	largestPiece  = 64 << 10
	// A cut falls where these bits of the rolling hash are zero.
	cutBits = uint64(1<<14-1) << 50
)

// gear is a fixed random number for each byte, for the rolling hash.
var gear = func() (numbers [256]uint64) {
	for i := range numbers {
		sum := sha256.Sum256([]byte{byte(i)})
		for _, b := range sum[:8] {
			numbers[i] = numbers[i]<<8 | uint64(b)
		}
	}
	return numbers
}()

// cut divides a value where its content says, so that a value that holds another
// one, at whatever place, shares most of its pieces with it.
func cut(value []byte) [][]byte {
	var pieces [][]byte
	for len(value) > 0 {
		end := min(len(value), largestPiece)
		var hash uint64
		for i := smallestPiece; i < end; i++ {
			if hash = hash<<1 + gear[value[i]]; hash&cutBits == 0 {
				end = i + 1
			}
		}
		pieces, value = append(pieces, value[:end]), value[end:]
	}
	return pieces
}
