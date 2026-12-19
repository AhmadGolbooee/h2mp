// Package config provides the M0 configuration precedence and redaction
// foundation. It is not a product configuration schema.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// MaxFileBytes bounds configuration file reads in the M0 skeleton loader.
const MaxFileBytes = 1 << 20

// Redactor removes or masks secret-like material from text destined for logs.
type Redactor interface {
	Redact(s string) string
}

// Loader loads a flat string key/value configuration map from a source.
type Loader interface {
	Load(ctx context.Context, path string) (map[string]string, error)
}

// JSONFileLoader loads a single JSON object whose values are strings.
// It is a minimal M0 contract implementation; product config formats are chosen later.
type JSONFileLoader struct{}

// Load reads and strictly decodes a JSON object of string values from path.
func (JSONFileLoader) Load(ctx context.Context, path string) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("config path is empty")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config file: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat config file: %w", err)
	}
	if info.Size() > MaxFileBytes {
		return nil, fmt.Errorf("config file exceeds %d bytes", MaxFileBytes)
	}

	decoder := json.NewDecoder(io.LimitReader(file, MaxFileBytes+1))
	var values map[string]string
	if err := decoder.Decode(&values); err != nil {
		return nil, fmt.Errorf("parse config file: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("config file must contain exactly one JSON object")
	}
	if values == nil {
		return nil, errors.New("config file must contain a JSON object")
	}
	return values, nil
}

// Source identifies the origin of a resolved value.
type Source string

const (
	SourceDefault Source = "default"
	SourceFile    Source = "file"
	SourceEnv     Source = "env"
	SourceFlag    Source = "flag"
)

// Value is a resolved configuration value with its origin.
type Value struct {
	Key    string
	Value  string
	Source Source
	Set    bool
}

// ResolveOptions describes one synthetic lookup for the precedence resolver.
type ResolveOptions struct {
	Key       string
	Default   string
	FlagValue *string
	EnvName   string
	LookupEnv func(string) (string, bool)
	File      map[string]string
}

// Resolve applies the documented precedence:
// explicit CLI flag > environment variable > config file > built-in default.
func Resolve(opts ResolveOptions) Value {
	if opts.FlagValue != nil {
		return Value{Key: opts.Key, Value: *opts.FlagValue, Source: SourceFlag, Set: true}
	}

	lookupEnv := opts.LookupEnv
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if opts.EnvName != "" {
		if value, ok := lookupEnv(opts.EnvName); ok {
			return Value{Key: opts.Key, Value: value, Source: SourceEnv, Set: true}
		}
	}

	if opts.File != nil {
		if value, ok := opts.File[opts.Key]; ok {
			return Value{Key: opts.Key, Value: value, Source: SourceFile, Set: true}
		}
	}

	return Value{Key: opts.Key, Value: opts.Default, Source: SourceDefault, Set: opts.Default != ""}
}

var (
	authorizationHeader = regexp.MustCompile(`(?i)\bAuthorization\b(\s*[:=]\s*)(?:Bearer\s+)?[^\s,;]+`)
	sensitiveAssignment = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api[_-]?key|authorization|recovery[_-]?key|private[_-]?key|master[_-]?key)\b(\s*[:=]\s*)([^\s,;]+)`)
	bearerToken         = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
)

// PatternRedactor masks obvious secret assignments and bearer tokens.
type PatternRedactor struct{}

// NewRedactor returns the default M0 text redactor.
func NewRedactor() Redactor {
	return PatternRedactor{}
}

// Redact masks obvious secret-like values in s.
func (PatternRedactor) Redact(s string) string {
	s = authorizationHeader.ReplaceAllString(s, "Authorization${1}[REDACTED]")
	s = bearerToken.ReplaceAllString(s, "Bearer [REDACTED]")
	return sensitiveAssignment.ReplaceAllString(s, "${1}${2}[REDACTED]")
}
