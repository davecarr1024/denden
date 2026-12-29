// Package credential names the credential formats that must not be published.
package credential

// Pattern matches known keys, tokens, and passwords in URLs. Group three
// preserves the scheme separator when the publisher removes a password.
const Pattern = `(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|\z)` +
	`|\b(gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})` +
	`|(://)[^/\s:@]+:[^/\s@]+@`
