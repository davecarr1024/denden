// Package config reads settings from the environment, so that the same image
// runs unchanged under Docker Compose and Kubernetes.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// DatabaseURL names the PostgreSQL connection string.
	DatabaseURL = "DENDEN_DATABASE_URL"
	// DatabaseURLFile names a file holding the connection string. Mounted
	// secrets arrive this way.
	DatabaseURLFile = "DENDEN_DATABASE_URL_FILE"
	// ListenAddr names the address the service listens on.
	ListenAddr = "DENDEN_LISTEN_ADDR"
	// HumanContracts names the contracts that a person fulfils, separated by
	// commas.
	HumanContracts = "DENDEN_HUMAN_CONTRACTS"
	// Lease names how long a worker may be silent before its task is given to
	// another, such as 30s.
	Lease = "DENDEN_LEASE"
	// ServerURL names the address of a Denden server, for its clients.
	ServerURL = "DENDEN_SERVER_URL"
	// WorkerName names a worker. By default it is the name of its host.
	WorkerName = "DENDEN_WORKER_NAME"

	defaultListenAddr = ":8080"
	defaultLease      = 30 * time.Second
	minLease          = 100 * time.Millisecond
)

// Config holds the settings of a Denden server.
type Config struct {
	DatabaseURL    string
	ListenAddr     string
	HumanContracts []string
	Lease          time.Duration
}

// Worker holds the settings of a Denden worker.
type Worker struct {
	ServerURL string
	Name      string
}

// Address returns where the server is, without anything secret that the URL may
// hold.
func (w Worker) Address() string {
	address, _ := url.Parse(w.ServerURL) // LoadWorker has checked it.
	return address.Scheme + "://" + address.Host
}

// LoadWorker reads a worker's configuration through getenv.
func LoadWorker(getenv func(string) string) (Worker, error) {
	w := Worker{ServerURL: getenv(ServerURL), Name: getenv(WorkerName)}
	// Neither the value nor the cause is shown, because the URL may hold a
	// password.
	if address, err := url.Parse(w.ServerURL); err != nil || address.Host == "" || address.Scheme != "http" && address.Scheme != "https" {
		return Worker{}, fmt.Errorf("set %s to an address that starts with http:// or https://", ServerURL)
	}
	if w.Name != "" {
		return w, nil
	}
	host, err := os.Hostname()
	w.Name = host
	return w, err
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
	lease, err := loadLease(getenv)
	if err != nil {
		return Config{}, err
	}
	humans := strings.FieldsFunc(getenv(HumanContracts), func(r rune) bool { return r == ',' || r == ' ' })
	return Config{
		DatabaseURL: databaseURL, ListenAddr: LoadListenAddr(getenv), HumanContracts: humans, Lease: lease,
	}, nil
}

// LoadListenAddr reads only the listen address, which has a default. The
// health check needs it but has no use for database credentials.
func LoadListenAddr(getenv func(string) string) string {
	if addr := getenv(ListenAddr); addr != "" {
		return addr
	}
	return defaultListenAddr
}

func loadLease(getenv func(string) string) (time.Duration, error) {
	text := getenv(Lease)
	if text == "" {
		return defaultLease, nil
	}
	lease, err := time.ParseDuration(text)
	if err != nil || lease < minLease {
		return 0, fmt.Errorf("%s must be a duration of at least %s, not %q", Lease, minLease, text)
	}
	return lease, nil
}

func loadDatabaseURL(getenv func(string) string) (string, error) {
	address, file := getenv(DatabaseURL), getenv(DatabaseURLFile)
	switch {
	case address != "" && file != "":
		return "", fmt.Errorf("set only one of %s and %s", DatabaseURL, DatabaseURLFile)
	case address != "":
		return address, nil
	case file == "":
		return "", fmt.Errorf("set %s or %s", DatabaseURL, DatabaseURLFile)
	}
	contents, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", DatabaseURLFile, err)
	}
	address = strings.TrimSpace(string(contents))
	if address == "" {
		return "", errors.New(DatabaseURLFile + " names an empty file")
	}
	return address, nil
}
