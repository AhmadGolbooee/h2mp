package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

func writeJSONOutput(stdout io.Writer, raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, trimmed, "", "  "); err != nil {
		_, err = stdout.Write(append(trimmed, '\n'))
		return err
	}
	pretty.WriteByte('\n')
	_, err := stdout.Write(pretty.Bytes())
	return err
}

func writeObjectOutput(stdout io.Writer, output string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if output == "json" {
		return writeJSONOutput(stdout, raw)
	}
	return writeTableOutput(stdout, raw)
}

func writeAPIOutput(stdout io.Writer, output string, resp *apiResponse) error {
	trimmed := bytes.TrimSpace(resp.body)
	if len(trimmed) == 0 {
		if output == "json" {
			_, _ = io.WriteString(stdout, "{}\n")
		}
		return nil
	}
	if output == "json" || !json.Valid(trimmed) {
		if output == "json" {
			return writeJSONOutput(stdout, trimmed)
		}
		_, err := stdout.Write(append(trimmed, '\n'))
		return err
	}
	return writeTableOutput(stdout, trimmed)
}

func formatCell(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		if strings.ContainsAny(v, "\n\r") {
			v = strings.ReplaceAll(v, "\r", "")
			v = strings.ReplaceAll(v, "\n", "\\n")
		}
		return v
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%v", v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(raw)
	}
}

func writeTableOutput(w io.Writer, raw []byte) error {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		_, err = w.Write(append(bytes.TrimSpace(raw), '\n'))
		return err
	}
	// Unwrap single-key envelopes for readability while keeping list output.
	if obj, ok := doc.(map[string]any); ok {
		if items, ok := obj["items"].([]any); ok {
			return writeRows(w, items)
		}
		keys := sortedKeys(obj)
		for _, key := range keys {
			val := obj[key]
			if isScalar(val) {
				if _, err := fmt.Fprintf(w, "%s: %s\n", key, formatCell(val)); err != nil {
					return err
				}
				continue
			}
			rawVal, _ := json.Marshal(val)
			if _, err := fmt.Fprintf(w, "%s: %s\n", key, string(rawVal)); err != nil {
				return err
			}
		}
		return nil
	}
	if list, ok := doc.([]any); ok {
		return writeRows(w, list)
	}
	_, err := fmt.Fprintf(w, "%s\n", formatCell(doc))
	return err
}

func writeRows(w io.Writer, items []any) error {
	if len(items) == 0 {
		_, err := io.WriteString(w, "(no items)\n")
		return err
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		for _, item := range items {
			if _, err := fmt.Fprintf(w, "%s\n", formatCell(item)); err != nil {
				return err
			}
		}
		return nil
	}
	colSet := map[string]bool{}
	for _, item := range items {
		if obj, ok := item.(map[string]any); ok {
			for key := range obj {
				colSet[key] = true
			}
		}
	}
	cols := make([]string, 0, len(colSet))
	for key := range colSet {
		cols = append(cols, key)
	}
	// Prefer id/name-ish column order first, then alphabetical.
	priority := map[string]int{"id": 0, "name": 1, "username": 1, "status": 2, "type": 3, "kind": 3}
	sort.Slice(cols, func(i, j int) bool {
		pi, iok := priority[cols[i]]
		pj, jok := priority[cols[j]]
		if iok && jok && pi != pj {
			return pi < pj
		}
		if iok != jok {
			return iok
		}
		return cols[i] < cols[j]
	})
	_ = first
	rows := make([][]string, 0, len(items)+1)
	rows = append(rows, cols)
	widths := make([]int, len(cols))
	for i, col := range cols {
		widths[i] = len(col)
	}
	for _, item := range items {
		obj, _ := item.(map[string]any)
		row := make([]string, len(cols))
		for i, col := range cols {
			row[i] = formatCell(obj[col])
			if len(row[i]) > widths[i] {
				widths[i] = len(row[i])
			}
		}
		rows = append(rows, row)
	}
	for r, row := range rows {
		var b strings.Builder
		for i, cell := range row {
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(cell)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-len(cell)))
			}
		}
		if _, err := fmt.Fprintln(w, strings.TrimRight(b.String(), " ")); err != nil {
			return err
		}
		if r == 0 {
			seps := make([]string, len(cols))
			for i := range cols {
				seps[i] = strings.Repeat("-", widths[i])
			}
			if _, err := fmt.Fprintln(w, strings.Join(seps, "  ")); err != nil {
				return err
			}
		}
	}
	return nil
}

func sortedKeys(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func isScalar(v any) bool {
	switch v.(type) {
	case nil, string, float64, bool:
		return true
	}
	return false
}

// deliverSecretBody handles one-time secret responses: it optionally writes
// the secret to --secret-fd (never argv) and redacts it from stdout output.
func (c *commandContext) deliverSecretBody(raw []byte, secretField string, warning string) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return raw, nil
	}
	secret, _ := obj[secretField].(string)
	if secret == "" {
		return raw, nil
	}
	if c.secretFD > 0 {
		f := os.NewFile(uintptr(c.secretFD), "secret-fd")
		if f == nil {
			return nil, usageErr("invalid --secret-fd")
		}
		if _, err := io.WriteString(f, secret+"\n"); err != nil {
			return nil, &cliError{message: fmt.Sprintf("write secret to fd %d: %v", c.secretFD, err), exit: 1}
		}
		redactSecretStrings(obj, secret)
		obj[secretField] = "[redacted: written to fd]"
		out, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	if warning != "" {
		_, _ = fmt.Fprintln(c.stderr, warning)
	}
	return trimmed, nil
}

func redactSecretStrings(value any, secret string) {
	if secret == "" {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			if text, ok := item.(string); ok && strings.Contains(text, secret) {
				typed[key] = strings.ReplaceAll(text, secret, "[redacted]")
				continue
			}
			redactSecretStrings(item, secret)
		}
	case []any:
		for i, item := range typed {
			if text, ok := item.(string); ok && strings.Contains(text, secret) {
				typed[i] = strings.ReplaceAll(text, secret, "[redacted]")
				continue
			}
			redactSecretStrings(item, secret)
		}
	}
}

// deliverRawSecret writes a standalone secret (e.g. init one-time password)
// to --secret-fd or requires a TTY before writing to stdout.
func (c *commandContext) deliverStandaloneSecret(secret string) error {
	if c.secretFD > 0 {
		f := os.NewFile(uintptr(c.secretFD), "secret-fd")
		if f == nil {
			return usageErr("invalid --secret-fd")
		}
		if _, err := io.WriteString(f, secret+"\n"); err != nil {
			return &cliError{message: fmt.Sprintf("write secret to fd %d: %v", c.secretFD, err), exit: 1}
		}
		return nil
	}
	if !isTTY(os.Stdout) {
		return usageErr("refusing to print a one-time secret to non-TTY stdout; use --secret-fd <fd> or run interactively")
	}
	_, _ = fmt.Fprintf(c.stdout, "one_time_password: %s\n", secret)
	_, _ = fmt.Fprintln(c.stdout, "Store this one-time password now; it is shown only once and must be changed at first login.")
	return nil
}
