// Package config reads settings from the environment, so that the same image
// runs unchanged under Docker Compose and Kubernetes.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	// DatabaseURL names the PostgreSQL connection string.
	DatabaseURL = "DENDEN_DATABASE_URL"
	// DatabaseURLFile names a file holding the connection string. Mounted
	// secrets arrive this way.
	DatabaseURLFile = "DENDEN_DATABASE_URL_FILE"
	// ListenAddr names the address the service listens on.
	ListenAddr = "DENDEN_LISTEN_ADDR"

	defaultListenAddr = ":8080"
)

// Config holds every setting of a Denden process.
type Config struct {
	DatabaseURL string
	ListenAddr  string
}

// Load reads the configuration through getenv.
func Load(getenv func(string) string) (Config, error) {
	databaseURL, err := loadDatabaseURL(getenv)
	if err != nil {
		return Config{}, err
	}
	// Other formats exist, but a password in them is easily quoted in an
	// error message. For the same reason, this one does not quote the value.
	if !strings.HasPrefix(databaseURL, "postgres://") && !strings.HasPrefix(databaseURL, "postgresql://") {
		return Config{}, errors.New("the database URL must start with postgres://")
	}
	return Config{DatabaseURL: databaseURL, ListenAddr: LoadListenAddr(getenv)}, nil
}

// LoadListenAddr reads only the listen address, which has a default. The
// health check needs it but has no use for database credentials.
func LoadListenAddr(getenv func(string) string) string {
	if addr := getenv(ListenAddr); addr != "" {
		return addr
	}
	return defaultListenAddr
}

func loadDatabaseURL(getenv func(string) string) (string, error) {
	url, file := getenv(DatabaseURL), getenv(DatabaseURLFile)
	switch {
	case url != "" && file != "":
		return "", fmt.Errorf("set only one of %s and %s", DatabaseURL, DatabaseURLFile)
	case url != "":
		return url, nil
	case file == "":
		return "", fmt.Errorf("set %s or %s", DatabaseURL, DatabaseURLFile)
	}
	contents, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", DatabaseURLFile, err)
	}
	url = strings.TrimSpace(string(contents))
	if url == "" {
		return "", errors.New(DatabaseURLFile + " names an empty file")
	}
	return url, nil
}
