package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/jo-cube/pbl/internal/codec"
)

func (c *cli) flushStdout() error {
	if out, ok := c.stdout.(interface{ Flush() error }); ok {
		return runtimeWrap(out.Flush())
	}
	return nil
}

func (c *cli) forInputRecords(inputFormat string, fields []string, sep string, fn func(codec.Record) error) error {
	check := func(rec codec.Record) error {
		if len(rec.Key) == 0 {
			return badInputf("line %d: empty key", rec.Line)
		}
		if err := fn(rec); err != nil {
			return fmt.Errorf("line %d: %w", rec.Line, err)
		}
		return nil
	}
	switch inputFormat {
	case "line":
		lr := codec.NewLineReader(c.stdin)
		for {
			line, n, err := lr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				if errors.Is(err, codec.ErrRecordTooLarge) {
					return badInputErr(err)
				}
				return runtimeErr(err)
			}
			if err := check(codec.Record{Key: line, Raw: line, Line: n}); err != nil {
				return err
			}
		}
	case "ndjson":
		return badInputErr(codec.ReadNDJSONRecords(c.stdin, fields, sep, check))
	default:
		return usagef("unknown input format %q", inputFormat)
	}
}

func (c *cli) writeJoin(rec codec.Record, value []byte, asField string, missing bool) error {
	obj := rec.JSON
	if missing {
		obj[asField] = nil
	} else {
		if len(value) == 0 {
			return badInputf("stored value for key %s is not valid JSON", quoteText(string(rec.Key)))
		}
		obj[asField] = json.RawMessage(value)
	}
	// Marshal validates RawMessages while encoding; input fields are already valid.
	out, err := json.Marshal(obj)
	if err != nil {
		return badInputf("stored value for key %s is not valid JSON", quoteText(string(rec.Key)))
	}
	return runtimeWrap(codec.WriteLine(c.stdout, out))
}

func (c *cli) writeRecord(key, value []byte, format string) error {
	switch format {
	case "line":
		return runtimeWrap(codec.WriteLine(c.stdout, value))
	case "keys":
		return runtimeWrap(codec.WriteLine(c.stdout, key))
	case "raw":
		_, err := c.stdout.Write(value)
		return runtimeWrap(err)
	case "kv":
		return runtimeWrap(codec.WriteKV(c.stdout, key, value))
	case "frame":
		return runtimeWrap(codec.WriteFramePut(c.stdout, key, value))
	case "ndjson", "keyed-ndjson":
		out, err := codec.FormatNDJSONValue(key, value, format == "keyed-ndjson")
		if err != nil {
			return badInputErr(err)
		}
		return runtimeWrap(codec.WriteLine(c.stdout, out))
	default:
		return usagef("unknown output format %q", format)
	}
}

func (c *cli) handleMissing(policy string, key []byte, format string) error {
	switch policy {
	case "error":
		return notFoundf("key %s not found", quoteText(string(key)))
	case "skip":
		return nil
	case "null":
		if format == "kv" {
			return runtimeWrap(codec.WriteKV(c.stdout, key, []byte("null")))
		}
		if format == "keyed-ndjson" {
			out, _ := json.Marshal(map[string]any{"_key": string(key), "_value": nil})
			return runtimeWrap(codec.WriteLine(c.stdout, out))
		}
		return runtimeWrap(codec.WriteLine(c.stdout, []byte("null")))
	default:
		return usagef("unknown missing policy %q", policy)
	}
}
