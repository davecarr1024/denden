// Command passkey is a throwaway trial, not a part of Denden. It finds out if the
// owner can sign an approval with a passkey on this laptop, so that anybody can
// check it later from public data alone. README.md has the steps.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const usage = `usage:
  passkey serve [-addr localhost:7391] FILE
      serve the page, and write the public key and the last approval to FILE
  passkey verify -key FINGERPRINT [-origin http://localhost:7391] [-rp localhost] FILE
      check FILE, without a network`

func main() {
	err := run(os.Args[1:], os.Stdout)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "serve":
		addr := flags.String("addr", "localhost:7391", "where Chrome opens the page")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New(usage)
		}
		return serve(*addr, flags.Arg(0), out)
	case "verify":
		var want expected
		flags.StringVar(&want.key, "key", "", "fingerprint of the public key, noted when it was enrolled")
		flags.StringVar(&want.origin, "origin", "http://localhost:7391", "exact address of the page")
		flags.StringVar(&want.rpID, "rp", "localhost", "site name of the passkey")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 || want.key == "" {
			return errors.New(usage)
		}
		return verify(flags.Arg(0), want, out)
	default:
		return errors.New(usage)
	}
}

func verify(path string, want expected, out io.Writer) error {
	r, err := readRecord(path)
	if err != nil {
		return err
	}
	report, err := r.check(want)
	if err != nil {
		return fmt.Errorf("REFUSED: %w", err)
	}
	_, err = fmt.Fprintf(out, "VALID\n%s\nThe signed text:\n\n%s\n", report, r.Approval.Statement)
	return err
}

func readRecord(path string) (record, error) {
	var r record
	text, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&r); err != nil {
		return r, fmt.Errorf("%s is not a file of this trial: %w", path, err)
	}
	// A second record or a damaged tail would be lost at the next write.
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return r, fmt.Errorf("%s is not a file of this trial: data after the record", path)
	}
	if _, err := r.Key.ecdsa(); err != nil {
		return r, fmt.Errorf("%s is not a file of this trial: %w", path, err)
	}
	return r, nil
}

func (r record) write(path string) error {
	text, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(text, '\n'), 0o644)
}
