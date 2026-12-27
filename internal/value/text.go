package value

import (
	"fmt"
	"strings"
)

// CheckText rejects text that PostgreSQL cannot store. Without this check, a
// request that can never succeed would look like a storage failure worth
// retrying.
func CheckText(what string, texts ...string) error {
	for _, text := range texts {
		if strings.ContainsRune(text, 0) {
			return fmt.Errorf("%s contains a zero byte", what)
		}
	}
	return nil
}
