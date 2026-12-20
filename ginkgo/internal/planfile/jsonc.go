package planfile

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// Strip turns JSONC into JSON by blanking out comments and trailing commas.
// It is length-preserving, with newlines kept in place, so an offset into the result is an offset into the original file.
func Strip(src []byte) ([]byte, error) {
	out := make([]byte, len(src))
	copy(out, src)

	blank := func(from, to int) {
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}

	start := 0
	if bytes.HasPrefix(src, byteOrderMark) {
		start = len(byteOrderMark)
		blank(0, start)
	}

	pendingComma := -1
	// last is the previous byte that is neither whitespace nor part of a comment
	last := byte(0)
	for i := start; i < len(src); {
		c := src[i]
		switch {
		case c == '"':
			pendingComma, last = -1, c
			i++
			for i < len(src) && src[i] != '"' && src[i] != '\n' {
				if src[i] == '\\' {
					i++
				}
				i++
			}
			if i < len(src) && src[i] == '"' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			end := i
			for end < len(src) && src[end] != '\n' {
				end++
			}
			blank(i, end)
			i = end
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := i + 2
			for end+1 < len(src) && !(src[end] == '*' && src[end+1] == '/') {
				end++
			}
			if end+1 >= len(src) {
				return nil, &SyntaxError{Offset: i, Message: "unterminated /* comment"}
			}
			blank(i, end+2)
			i = end + 2
		case c == ',':
			if last == '{' || last == '[' || last == ',' {
				return nil, &SyntaxError{Offset: i, Message: "unexpected ','"}
			}
			pendingComma, last = i, c
			i++
		case c == ']' || c == '}':
			if pendingComma >= 0 {
				out[pendingComma] = ' '
			}
			pendingComma, last = -1, c
			i++
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		default:
			pendingComma, last = -1, c
			i++
		}
	}
	return out, nil
}

// SyntaxError is a problem at a byte offset of the file
type SyntaxError struct {
	Offset  int
	Message string
}

func (e *SyntaxError) Error() string { return e.Message }

// LineCol converts a byte offset into a 1-based line and column, counting columns in characters
func LineCol(src []byte, offset int) (line int, col int) {
	offset = min(max(offset, 0), len(src))
	line, col = 1, 1
	start := 0
	if bytes.HasPrefix(src, byteOrderMark) {
		start = len(byteOrderMark)
	}
	for i := start; i < offset; {
		if src[i] == '\n' {
			line, col = line+1, 1
			i++
			continue
		}
		_, size := utf8.DecodeRune(src[i:])
		i += size
		col++
	}
	return line, col
}

func position(path string, src []byte, offset int) string {
	line, col := LineCol(src, offset)
	return fmt.Sprintf("%s:%d:%d", path, line, col)
}
