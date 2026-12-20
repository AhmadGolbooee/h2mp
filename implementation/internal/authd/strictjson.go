package authd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var (
	errStrictDepth     = errors.New("json nesting too deep")
	errStrictDuplicate = errors.New("duplicate json key")
)

// decodeStrictJSON rejects invalid UTF-8, duplicate keys, excessive nesting,
// trailing data and unknown fields. maxBytes bounds the input.
func decodeStrictJSON(data []byte, dst any, maxBytes int, maxDepth int) error {
	if len(data) == 0 || len(data) > maxBytes {
		return errors.New("json body missing or exceeds limit")
	}
	if !utf8.Valid(data) {
		return errors.New("invalid utf-8")
	}
	if maxDepth <= 0 {
		maxDepth = 12
	}
	value, err := parseStrictValue(data, maxDepth)
	if err != nil {
		return err
	}
	if _, ok := value.(map[string]any); !ok {
		return errors.New("json object required")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func parseStrictValue(data []byte, maxDepth int) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseStrictToken(dec, 0, maxDepth)
	if err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return value, nil
}

func parseStrictToken(dec *json.Decoder, depth, maxDepth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		if depth+1 > maxDepth {
			return nil, errStrictDepth
		}
		out := make(map[string]any)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("invalid object key")
			}
			if _, exists := out[key]; exists {
				return nil, errStrictDuplicate
			}
			val, err := parseStrictToken(dec, depth+1, maxDepth)
			if err != nil {
				return nil, err
			}
			out[key] = val
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("unterminated object")
		}
		return out, nil
	case '[':
		if depth+1 > maxDepth {
			return nil, errStrictDepth
		}
		var out []any
		for dec.More() {
			val, err := parseStrictToken(dec, depth+1, maxDepth)
			if err != nil {
				return nil, err
			}
			out = append(out, val)
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("unterminated array")
		}
		return out, nil
	default:
		return nil, errors.New("unexpected delimiter")
	}
}
