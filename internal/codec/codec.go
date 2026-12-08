package codec

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const MaxRecordBytes = 64 << 20

var ErrRecordTooLarge = errors.New("record exceeds 64 MiB")

type Record struct {
	Key   []byte
	Value []byte
	Raw   []byte
	Line  int64
	JSON  map[string]json.RawMessage
}

type ApplyRecord struct {
	Delete bool
	Key    []byte
	Value  []byte
	Line   int64
	Bytes  int64
}

type LineReader struct {
	r    *bufio.Reader
	line int64
}

func NewLineReader(r io.Reader) *LineReader {
	return &LineReader{r: bufio.NewReaderSize(r, 64*1024)}
}

func (r *LineReader) Next() ([]byte, int64, error) {
	out, _, err := readUntil(r.r, '\n', MaxRecordBytes+1)
	if err == io.EOF && len(out) == 0 {
		return nil, r.line, io.EOF
	}
	if err != nil && err != io.EOF {
		return nil, r.line + 1, fmt.Errorf("line %d: %w", r.line+1, err)
	}
	r.line++
	out = TrimLine(out)
	if len(out) > MaxRecordBytes {
		return nil, r.line, fmt.Errorf("line %d: %w", r.line, ErrRecordTooLarge)
	}
	return out, r.line, nil
}

func ReadRaw(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxRecordBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxRecordBytes {
		return nil, ErrRecordTooLarge
	}
	return b, nil
}

func TrimLine(b []byte) []byte {
	b = bytes.TrimSuffix(b, []byte{'\n'})
	b = bytes.TrimSuffix(b, []byte{'\r'})
	return b
}

func ParseKV(line []byte) (Record, error) {
	i := bytes.IndexByte(line, '\t')
	if i < 0 {
		return Record{}, fmt.Errorf("missing tab")
	}
	if i == 0 {
		return Record{}, fmt.Errorf("empty key")
	}
	return Record{Key: line[:i], Value: line[i+1:]}, nil
}

// Record byte slices passed to fn are valid only until fn returns.
func ReadKVRecords(r io.Reader, fn func(Record) error) error {
	lr := NewLineReader(r)
	for {
		line, n, err := lr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rec, err := ParseKV(line)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		rec.Raw = line
		rec.Line = n
		if err := fn(rec); err != nil {
			return err
		}
	}
}

// Record byte slices passed to fn are valid only until fn returns.
func ReadLineRecords(r io.Reader, keyMode string, fn func(Record) error) error {
	lr := NewLineReader(r)
	for {
		line, n, err := lr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		key := line
		if keyMode == "line-number" {
			key = []byte(strconv.FormatInt(n, 10))
		}
		if len(key) == 0 {
			return fmt.Errorf("line %d: empty key", n)
		}
		if err := fn(Record{
			Key: key, Value: line, Raw: line, Line: n,
		}); err != nil {
			return err
		}
	}
}

// Record byte slices passed to fn are valid only until fn returns.
func ReadNDJSONRecords(r io.Reader, fields []string, sep string, fn func(Record) error) error {
	lr := NewLineReader(r)
	for {
		line, n, err := lr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(line, &obj); err != nil {
			return fmt.Errorf("line %d: invalid json: %w", n, err)
		}
		key, err := ExtractKey(obj, fields, sep)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		if err := fn(Record{
			Key: []byte(key), Value: line, Raw: line, Line: n, JSON: obj,
		}); err != nil {
			return err
		}
	}
}

// ApplyRecord slices passed to fn are valid only until fn returns.
func ReadKcatApplyRecords(r io.Reader, fn func(ApplyRecord) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	// Preserve keys across reader refills without retaining oversized keys.
	var keyBuf, valueBuf [64 * 1024]byte
	var line, total int64
	for {
		key, n, err := readUntil(br, '\t', MaxRecordBytes)
		total += n
		if err == io.EOF && len(key) == 0 {
			return nil
		}
		line++
		if errors.Is(err, ErrRecordTooLarge) {
			return fmt.Errorf("record %d: %w", line, err)
		}
		if err != nil {
			return fmt.Errorf("record %d: missing key separator", line)
		}
		if len(key) == 0 {
			return fmt.Errorf("record %d: empty key", line)
		}
		key = append(keyBuf[:0], key...)
		sizeText, n, err := readUntil(br, '\t', MaxRecordBytes)
		total += n
		if errors.Is(err, ErrRecordTooLarge) {
			return fmt.Errorf("record %d: %w", line, err)
		}
		if err != nil {
			return fmt.Errorf("record %d: missing payload length separator", line)
		}
		size, err := strconv.ParseInt(string(sizeText), 10, 64)
		if err != nil || size < -1 {
			return fmt.Errorf("record %d: invalid payload length", line)
		}
		if size > MaxRecordBytes {
			return fmt.Errorf("record %d: %w", line, ErrRecordTooLarge)
		}
		rec := ApplyRecord{Delete: size == -1, Key: key, Line: line}
		if size >= 0 {
			rec.Value = sizedBuffer(valueBuf[:], int(size))
			nn, err := io.ReadFull(br, rec.Value)
			total += int64(nn)
			if err != nil {
				return fmt.Errorf("record %d: truncated payload", line)
			}
		}
		trailer, err := br.ReadByte()
		if err == nil {
			total++
			if trailer != '\n' {
				return fmt.Errorf("record %d: missing record newline", line)
			}
		} else if err != io.EOF {
			return err
		}
		rec.Bytes = total
		if err := fn(rec); err != nil {
			return err
		}
		if err == io.EOF {
			return nil
		}
	}
}

// ApplyRecord slices passed to fn are valid only until fn returns.
func ReadFrameApplyRecords(r io.Reader, fn func(ApplyRecord) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var bodyBuf [64 * 1024]byte
	var line, total int64
	for {
		header, n, err := readUntil(br, '\n', MaxRecordBytes)
		if err == io.EOF && len(header) == 0 {
			return nil
		}
		line++
		total += n
		if errors.Is(err, ErrRecordTooLarge) {
			return fmt.Errorf("record %d: %w", line, err)
		}
		if err != nil {
			return fmt.Errorf("record %d: truncated header", line)
		}
		rec, body, err := parseFrameHeader(header, line, bodyBuf[:])
		if err != nil {
			return err
		}
		bodyN, err := io.ReadFull(br, body)
		total += int64(bodyN)
		if err != nil {
			return fmt.Errorf("record %d: truncated body", line)
		}
		rec.Bytes = total
		if err := fn(rec); err != nil {
			return err
		}
	}
}

func parseFrameHeader(header []byte, line int64, scratch []byte) (ApplyRecord, []byte, error) {
	if len(header) == 0 {
		return ApplyRecord{}, nil, fmt.Errorf("record %d: empty header", line)
	}
	op, lengths, ok := bytes.Cut(header, spaceBytes)
	if !ok || len(op) != 1 {
		return ApplyRecord{}, nil, fmt.Errorf("record %d: unknown operation", line)
	}
	switch op[0] {
	case 'P':
		keyText, valueText, ok := bytes.Cut(lengths, spaceBytes)
		if !ok || bytes.Contains(valueText, spaceBytes) {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: invalid put header", line)
		}
		keyLen, valueLen, err := parseFrameLengths(keyText, valueText)
		if err != nil {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: %w", line, err)
		}
		if keyLen > MaxRecordBytes || valueLen > MaxRecordBytes {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: %w", line, ErrRecordTooLarge)
		}
		body := sizedBuffer(scratch, keyLen+valueLen)
		return ApplyRecord{Key: body[:keyLen], Value: body[keyLen:], Line: line}, body, nil
	case 'D':
		if bytes.Contains(lengths, spaceBytes) {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: invalid delete header", line)
		}
		keyLen, err := parseFrameLength(lengths)
		if err != nil {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: %w", line, err)
		}
		if keyLen > MaxRecordBytes {
			return ApplyRecord{}, nil, fmt.Errorf("record %d: %w", line, ErrRecordTooLarge)
		}
		key := sizedBuffer(scratch, keyLen)
		return ApplyRecord{Delete: true, Key: key, Line: line}, key, nil
	default:
		return ApplyRecord{}, nil, fmt.Errorf("record %d: unknown operation", line)
	}
}

// Reuse bounded scratch space; an oversized record must not grow the retained buffer.
func sizedBuffer(scratch []byte, size int) []byte {
	if size <= len(scratch) {
		return scratch[:size]
	}
	return make([]byte, size)
}

func parseFrameLengths(keyText, valueText []byte) (int, int, error) {
	keyLen, err := parseFrameLength(keyText)
	if err != nil {
		return 0, 0, err
	}
	valueLen, err := parseFrameLength(valueText)
	return keyLen, valueLen, err
}

func parseFrameLength(s []byte) (int, error) {
	n, err := strconv.Atoi(string(s))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid length")
	}
	return n, nil
}

func readUntil(r *bufio.Reader, delim byte, maxBytes int) ([]byte, int64, error) {
	var out []byte
	var n int64
	for {
		part, err := r.ReadSlice(delim)
		n += int64(len(part))
		contentLen := len(out) + len(part)
		if err == nil {
			contentLen--
		}
		if contentLen > maxBytes {
			return nil, n, ErrRecordTooLarge
		}
		if len(out) == 0 && err != bufio.ErrBufferFull {
			if err == nil {
				return part[:len(part)-1], n, nil
			}
			return part, n, err
		}
		out = append(out, part...)
		if err == nil {
			return out[:len(out)-1], n, nil
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return out, n, err
	}
}

var (
	tabBytes     = []byte{'\t'}
	newlineBytes = []byte{'\n'}
	spaceBytes   = []byte{' '}
)

func ExtractKey(obj map[string]json.RawMessage, fields []string, sep string) (string, error) {
	if len(fields) == 0 {
		return "", fmt.Errorf("missing key field")
	}
	if len(fields) > 1 && len(sep) != 1 {
		return "", fmt.Errorf("compound key separator must be one byte")
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		v, ok := LookupField(obj, field)
		if !ok {
			return "", fmt.Errorf("missing key field %q", field)
		}
		s, err := CanonicalKey(v)
		if err != nil {
			return "", fmt.Errorf("invalid key field %q: %w", field, err)
		}
		if len(fields) > 1 && strings.Contains(s, sep) {
			return "", fmt.Errorf("key field %q contains separator %q", field, sep)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, sep), nil
}

func LookupField(obj map[string]json.RawMessage, path string) (json.RawMessage, bool) {
	parts := strings.Split(path, ".")
	for i, part := range parts {
		value, ok := obj[part]
		if !ok || i == len(parts)-1 {
			return value, ok
		}
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(value, &nested); err != nil {
			return nil, false
		}
		obj = nested
	}
	return nil, false
}

func CanonicalKey(v json.RawMessage) (string, error) {
	var s *string
	if err := json.Unmarshal(v, &s); err != nil || s == nil {
		return "", fmt.Errorf("key fields must be strings")
	}
	return *s, nil
}

func WriteKV(w io.Writer, key, value []byte) error {
	if _, err := w.Write(key); err != nil {
		return err
	}
	if _, err := w.Write(tabBytes); err != nil {
		return err
	}
	return WriteLine(w, value)
}

func WriteLine(w io.Writer, value []byte) error {
	if _, err := w.Write(value); err != nil {
		return err
	}
	_, err := w.Write(newlineBytes)
	return err
}

func WriteFramePut(w io.Writer, key, value []byte) error {
	if len(key) > MaxRecordBytes || len(value) > MaxRecordBytes {
		return ErrRecordTooLarge
	}
	var buf [64]byte
	header := append(buf[:0], 'P', ' ')
	header = strconv.AppendInt(header, int64(len(key)), 10)
	header = append(header, ' ')
	header = strconv.AppendInt(header, int64(len(value)), 10)
	header = append(header, '\n')
	if _, err := w.Write(header); err != nil {
		return err
	}
	if _, err := w.Write(key); err != nil {
		return err
	}
	_, err := w.Write(value)
	return err
}

func FormatNDJSONValue(key, value []byte, includeKey bool) ([]byte, error) {
	if !includeKey {
		if !json.Valid(value) {
			return nil, fmt.Errorf("value is not valid JSON")
		}
		if bytes.IndexAny(value, "\r\n") < 0 {
			return value, nil
		}
		var out bytes.Buffer
		if err := json.Compact(&out, value); err != nil {
			return nil, fmt.Errorf("value is not valid JSON: %w", err)
		}
		return out.Bytes(), nil
	}
	if len(value) == 0 {
		return nil, fmt.Errorf("value is not valid JSON")
	}
	out, err := json.Marshal(struct {
		Key   string          `json:"_key"`
		Value json.RawMessage `json:"_value"`
	}{string(key), value})
	if err != nil {
		return nil, fmt.Errorf("value is not valid JSON: %w", err)
	}
	return out, nil
}
