// Package config reads settings from the environment, so that the same image
// runs unchanged under Docker Compose and Kubernetes.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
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
	// LogAll names a setting that has every answered request logged, also a quick one that succeeded.
	LogAll = "DENDEN_LOG_ALL"
	// PeopleAddr names the address of the entrance for people, apart from ListenAddr, where
	// workers come in. No worker may reach it. Without it, ListenAddr serves both, which
	// only a copy without a PublicName may, as for development. A name may stand for several
	// addresses, of which the server takes its own.
	PeopleAddr = "DENDEN_PEOPLE_ADDR"
	// People names who may act on this copy, separated by commas, as its proxy names them. With
	// a PublicName, everybody else only reads. The names are private, so none is logged.
	People = "DENDEN_PEOPLE"
	// Instance names this copy in the browser.
	Instance = "DENDEN_INSTANCE"
	// ServerNames names the hosts, besides localhost, under which clients reach
	// the service, separated by commas. If ListenAddr has a name, it belongs here
	// too, for the health check.
	ServerNames = "DENDEN_SERVER_NAMES"
	// PublicName names the host under which people's own devices reach this copy, over
	// https. Only a copy that has one sends alerts, so that the copy on which an
	// upgrade is tried, with the same data and secret, sends none.
	PublicName = "DENDEN_PUBLIC_NAME"
	// Heartbeat holds the address, which is a secret, that hears after each look for
	// trouble that this copy is alive. Only the copy that is relied on has one.
	Heartbeat = "DENDEN_HEARTBEAT_URL"
	// WentBack is the commit of a version that was tried and not kept.
	WentBack = "DENDEN_WENT_BACK"
	// Unproven is the backup that the last trial of it could not restore.
	Unproven = "DENDEN_UNPROVEN"
	// HumanContracts names the contracts that a person fulfils, separated by
	// commas.
	HumanContracts = "DENDEN_HUMAN_CONTRACTS"
	// Lease names how long a worker may be silent before its task is given to
	// another, such as 30s.
	Lease = "DENDEN_LEASE"
	// ServerURL names the address of a Denden server, for its clients.
	ServerURL = "DENDEN_SERVER_URL"
	// WorkerSecret holds the secret that a server's workers share. Whoever knows it
	// can do a worker's job.
	WorkerSecret = "DENDEN_WORKER_SECRET"
	// RunAs names the user that a worker becomes once it has read its settings, if
	// root started it, so that the programs it starts cannot read them.
	RunAs = "DENDEN_RUN_AS"
	// WorkerName names a worker. By default it is the name of its host.
	WorkerName = "DENDEN_WORKER_NAME"
	// Compare names how a worker compares claims with facts: rules or claude,
	// either of them with -per-project, or none to leave it to other workers.
	Compare = "DENDEN_COMPARE"
	// RouteWrites lets the server choose between registered subscription writers.
	RouteWrites = "DENDEN_ROUTE_WRITES"
	// Write names who writes changes in a worker: claude, or none, which is the
	// default. A worker that writes does nothing else, one task at a time.
	Write = "DENDEN_WRITE"
	// ClaudeModel names the model that Claude Code uses.
	ClaudeModel = "DENDEN_CLAUDE_MODEL"
	// JudgeModel names the model that Claude Code judges changes with, where it writes.
	JudgeModel = "DENDEN_CLAUDE_JUDGE_MODEL"
	// ClaudeBudget names what is set aside for one answer, in dollars.
	ClaudeBudget = "DENDEN_CLAUDE_BUDGET"
	// GitHubRepository names the repository that a publisher serves, as
	// owner/name.
	GitHubRepository = "DENDEN_GITHUB_REPOSITORY"
	// GitHubAppID names the GitHub App that a publisher acts as.
	GitHubAppID = "DENDEN_GITHUB_APP_ID"
	// GitHubInstallation names where that App is installed.
	GitHubInstallation = "DENDEN_GITHUB_INSTALLATION_ID"
	// GitHubAPI names the address of GitHub's API, if not the public one.
	GitHubAPI = "DENDEN_GITHUB_API"
	// GitHubKey holds the App's private key itself, as GitHub gives it.
	GitHubKey = "DENDEN_GITHUB_KEY"

	// ClaudeQuota names the plan that Claude Code's login draws on, such as
	// claude-plan, if it bills no money. Without it, answers count as billed.
	ClaudeQuota = "DENDEN_CLAUDE_QUOTA"
	// MonthlyBudget names the most that all requests together may spend in a
	// calendar month, in dollars. Without it, no paid attempt starts.
	MonthlyBudget = "DENDEN_MONTHLY_BUDGET"
	// CodexPlanCeiling names how much of the ChatGPT plan Denden may use in each
	// of its windows, in percent.
	CodexPlanCeiling = "DENDEN_CODEX_PLAN_CEILING"
	// Review names the model that a worker reviews changes with: codex, claude,
	// or none, which leaves reviews to other workers.
	Review = "DENDEN_REVIEW"
	// CodexModel names the model that Codex uses.
	CodexModel = "DENDEN_CODEX_MODEL"
	// CodexCharge names what one answer of Codex counts against the cap of a
	// request, in dollars. It is not money, because a plan pays for it.
	CodexCharge = "DENDEN_CODEX_CHARGE"
	// DefaultPlanCeiling is how much of a plan Denden uses in each of its windows
	// unless told otherwise, in percent.
	DefaultPlanCeiling = 80
	// MaxPlanCeiling is the highest ceiling that may be set, so that one answer
	// can overshoot and the owner of the plan still has some of it left.
	MaxPlanCeiling = 90
	// Person names whoever answers questions. By default it is the user who
	// runs the command.
	Person = "DENDEN_PERSON"
	// Command names how people call this program, for the commands that it tells
	// them to run.
	Command = "DENDEN_COMMAND"

	// DenURL is where people's commands go unless told otherwise: Den, as
	// scripts/den.sh starts it.
	DenURL = "http://localhost:7373"

	// DevelopmentSecret is what compose.yaml gives a copy for development. Everyone
	// can read it there.
	DevelopmentSecret = "development-only"
	minSecret         = 16 // characters
	// den is the Instance that compose.yaml gives to the copy that scripts/den.sh runs.
	den = "Den"

	defaultListenAddr = "127.0.0.1:8080"
	defaultCommand    = "denden"
	defaultLease      = 30 * time.Second
	minLease          = 100 * time.Millisecond

	defaultCompare      = "rules"
	defaultWrite        = "none"
	defaultClaudeModel  = "sonnet"
	defaultJudgeModel   = "opus"
	defaultClaudeBudget = "0.50"
	defaultReview       = "none"
	defaultCodexModel   = "gpt-6.2-astra"
	defaultCodexCharge  = "0.50"
	minClaudeBudget     = 0.01 // dollars; less than this does not buy one reply
	maxClaudeBudget     = 100  // dollars
	maxMonthlyBudget    = 1e6  // dollars; more is surely a mistake
)

// Config holds the settings of a Denden server.
type Config struct {
	RouteWrites bool
	Instance    string
	DatabaseURL string
	ListenAddr  string
	PeopleAddr  string
	People      []string
	ServerNames []string
	PublicName  string
	// Heartbeat is secret.
	Heartbeat      string
	WentBack       string
	Unproven       string
	Command        string
	HumanContracts []string
	Lease          time.Duration
	// MonthlyBudget is in millionths of a dollar.
	MonthlyBudget int64
}

// Worker holds the settings of a Denden worker.
type Worker struct {
	ServerURL   string
	Name        string
	Compare     string
	Write       string
	ClaudeModel string
	JudgeModel  string
	// ClaudeBudget is in millionths of a dollar.
	ClaudeBudget int64
	ClaudeQuota  string
	// CodexPlanCeiling is in percent.
	CodexPlanCeiling int
	Review           string
	CodexModel       string
	// CodexCharge is in millionths of a dollar.
	CodexCharge int64
}

// Publisher holds the settings of the worker that writes to GitHub.
type Publisher struct {
	ServerURL, Name, Repository string
	// API is the address of GitHub's API.
	API                 string
	AppID, Installation int64
	// Key is the private key of the App. It is secret.
	Key []byte
}

// LoadPublisher reads the configuration of a publisher through getenv.
func LoadPublisher(getenv func(string) string) (Publisher, error) {
	// A publisher needs what every worker needs to reach the server.
	worker, err := LoadWorker(getenv)
	if err != nil {
		return Publisher{}, err
	}
	p := Publisher{ServerURL: worker.ServerURL, Name: worker.Name, Repository: getenv(GitHubRepository),
		API: cmp.Or(getenv(GitHubAPI), "https://api.github.com")}
	if owner, name, found := strings.Cut(p.Repository, "/"); !found || owner == "" || name == "" {
		return Publisher{}, fmt.Errorf("%s must be given as owner/name", GitHubRepository)
	}
	for _, setting := range []struct {
		name string
		into *int64
	}{{GitHubAppID, &p.AppID}, {GitHubInstallation, &p.Installation}} {
		*setting.into, err = strconv.ParseInt(getenv(setting.name), 10, 64)
		if err != nil || *setting.into <= 0 {
			return Publisher{}, fmt.Errorf("%s must be a number that GitHub gave", setting.name)
		}
	}
	key := getenv(GitHubKey)
	if key == "" {
		return Publisher{}, fmt.Errorf("set %s", GitHubKey)
	}
	p.Key = []byte(key)
	return p, nil
}

// LoadWorkerSecret reads the secret that a server shares with its workers. An error
// never shows it.
func LoadWorkerSecret(getenv func(string) string) (string, error) {
	secret := getenv(WorkerSecret)
	switch {
	case strings.ContainsFunc(secret, func(r rune) bool { return r < ' ' || r > '~' }):
		return "", fmt.Errorf("%s must be one line of plain ASCII, because it is sent in a header", WorkerSecret)
	case len(secret) < minSecret:
		return "", fmt.Errorf("set %s to at least %d characters, the same for the server and its workers", WorkerSecret, minSecret)
	case secret == DevelopmentSecret && getenv(Instance) == den:
		// An older scripts/den.sh does not know that Den needs one.
		return "", fmt.Errorf("%s is the one for development, which everyone knows: start Den with the scripts/den.sh of this version", WorkerSecret)
	}
	return secret, nil
}

// Client holds the settings of someone who uses Denden from a command line.
type Client struct {
	ServerURL string
	Person    string
	Command   string
}

// LoadClient reads the configuration of a command line through getenv.
func LoadClient(getenv func(string) string) (Client, error) {
	server, err := loadServerURL(func(key string) string { return cmp.Or(getenv(key), DenURL) })
	if err != nil {
		return Client{}, err
	}
	command := loadCommand(getenv)
	if getenv(Command) == "" {
		// A command to repeat must not go to another server than the first time,
		// whatever the settings are by then.
		shown := address(server)
		if shown != strings.TrimSuffix(server, "/") {
			// The rest may be secret. This is refused until somebody fills it in.
			shown = "'the same as before'"
		}
		command = ServerURL + "=" + shown + " " + command
	}
	return Client{ServerURL: server, Person: cmp.Or(getenv(Person), getenv("USER")), Command: command}, nil
}

func loadCommand(getenv func(string) string) string { return cmp.Or(getenv(Command), defaultCommand) }

// Address returns where the server is, without anything secret that the URL may
// hold.
func (c Client) Address() string { return address(c.ServerURL) }

func address(server string) string {
	parsed, _ := url.Parse(server) // loadServerURL has checked it.
	return parsed.Scheme + "://" + parsed.Host
}

func loadServerURL(getenv func(string) string) (string, error) {
	server := getenv(ServerURL)
	// Neither the value nor the cause is shown, because the URL may hold a
	// password.
	if address, err := url.Parse(server); err != nil || address.Host == "" || address.Scheme != "http" && address.Scheme != "https" {
		return "", fmt.Errorf("set %s to an address that starts with http:// or https://", ServerURL)
	}
	return server, nil
}

// Address returns where the server is, without anything secret that the URL may
// hold.
func (w Worker) Address() string { return address(w.ServerURL) }

// LoadWorker reads a worker's configuration through getenv.
func LoadWorker(getenv func(string) string) (Worker, error) {
	server, err := loadServerURL(getenv)
	if err != nil {
		return Worker{}, err
	}
	budget, err := dollars(getenv, ClaudeBudget, defaultClaudeBudget)
	if err != nil {
		return Worker{}, err
	}
	charge, err := dollars(getenv, CodexCharge, defaultCodexCharge)
	if err != nil {
		return Worker{}, err
	}
	ceiling, err := planCeiling(getenv, CodexPlanCeiling)
	if err != nil {
		return Worker{}, err
	}
	w := Worker{
		ServerURL: server, Name: getenv(WorkerName),
		Compare: cmp.Or(getenv(Compare), defaultCompare), Write: cmp.Or(getenv(Write), defaultWrite),
		ClaudeModel: cmp.Or(getenv(ClaudeModel), defaultClaudeModel), ClaudeBudget: budget,
		JudgeModel:       cmp.Or(getenv(JudgeModel), defaultJudgeModel),
		ClaudeQuota:      getenv(ClaudeQuota),
		CodexPlanCeiling: ceiling,
		Review:           cmp.Or(getenv(Review), defaultReview),
		CodexModel:       cmp.Or(getenv(CodexModel), defaultCodexModel),
		CodexCharge:      charge,
	}
	if w.Name != "" {
		return w, nil
	}
	host, err := os.Hostname()
	w.Name = host
	return w, err
}

// dollars reads what one answer counts, in millionths of a dollar.
func dollars(getenv func(string) string, name, otherwise string) (int64, error) {
	value := cmp.Or(getenv(name), otherwise)
	amount, err := strconv.ParseFloat(value, 64)
	if err != nil || !(amount >= minClaudeBudget && amount <= maxClaudeBudget) {
		return 0, fmt.Errorf("%s must be a number of dollars from %.2f to %d, not %q", name, minClaudeBudget, maxClaudeBudget, value)
	}
	return int64(math.Round(amount * 1e6)), nil
}

// planCeiling reads how much of a plan may be used, in percent.
func planCeiling(getenv func(string) string, name string) (int, error) {
	value := cmp.Or(getenv(name), strconv.Itoa(DefaultPlanCeiling))
	percent, err := strconv.Atoi(value)
	if err != nil || percent < 1 || percent > MaxPlanCeiling {
		return 0, fmt.Errorf("%s must be a whole number from 1 to %d, not %q", name, MaxPlanCeiling, value)
	}
	return percent, nil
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
	monthly, err := loadMonthlyBudget(getenv)
	if err != nil {
		return Config{}, err
	}
	return Config{
		RouteWrites:   getenv(RouteWrites) == "1",
		MonthlyBudget: monthly,
		Instance:      getenv(Instance),
		PeopleAddr:    getenv(PeopleAddr),
		People:        list(getenv(People)),
		DatabaseURL:   databaseURL, ListenAddr: LoadListenAddr(getenv), Lease: lease, Command: loadCommand(getenv),
		ServerNames: list(getenv(ServerNames)), PublicName: getenv(PublicName), HumanContracts: list(getenv(HumanContracts)),
		Heartbeat: getenv(Heartbeat), WentBack: getenv(WentBack), Unproven: getenv(Unproven),
	}, nil
}

func loadMonthlyBudget(getenv func(string) string) (int64, error) {
	text := getenv(MonthlyBudget)
	if text == "" {
		return 0, nil
	}
	dollars, err := strconv.ParseFloat(text, 64)
	if err != nil || !(dollars >= 0 && dollars <= maxMonthlyBudget) {
		return 0, fmt.Errorf("%s must be a number of dollars from 0 to %.0f, not %q", MonthlyBudget, maxMonthlyBudget, text)
	}
	return int64(math.Round(dollars * 1e6)), nil
}

func list(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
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
