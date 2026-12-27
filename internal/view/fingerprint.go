package view

import (
	"crypto/sha256"
	"encoding/binary"

	"google.golang.org/protobuf/types/known/anypb"

	"github.com/davecarr1024/denden/internal/contract"
)

// fingerprint identifies a question: a contract, its version, and a canonical
// input. It leaves out the implementation, because any implementation of a
// contract may answer for any other.
func fingerprint(d contract.Definition, input *anypb.Any) []byte {
	hash := sha256.New()
	for _, part := range [][]byte{
		[]byte(d.Name),
		binary.BigEndian.AppendUint32(nil, uint32(d.Version)),
		[]byte(input.MessageName()),
		input.Value,
	} {
		// Lengths keep different parts from running together into the same
		// bytes. Writing to a hash never fails.
		_ = binary.Write(hash, binary.BigEndian, uint64(len(part)))
		_, _ = hash.Write(part)
	}
	return hash.Sum(nil)
}
