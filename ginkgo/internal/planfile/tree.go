package planfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type nodeKind int

const (
	kindObject nodeKind = iota
	kindArray
	kindString
	kindNumber
	kindBool
	kindNull
)

func (k nodeKind) String() string {
	return [...]string{"an object", "an array", "a string", "a number", "a boolean", "null"}[k]
}

// node is a JSON value that remembers where in the file it started
type node struct {
	kind    nodeKind
	pos     int
	str     string
	num     json.Number
	boolean bool
	members []member
	elems   []*node
}

type member struct {
	key    string
	keyPos int
	val    *node
}

// parseTree reads one JSON document.  Its errors carry the offset at which the problem was found.
func parseTree(data []byte) (*node, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	root, err := parseValue(dec, data)
	if err != nil {
		return nil, err
	}
	start := tokenStart(dec, data)
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &SyntaxError{Offset: start, Message: "unexpected content after the top-level value"}
	}
	return root, nil
}

func tokenStart(dec *json.Decoder, data []byte) int {
	offset := int(dec.InputOffset())
	for offset < len(data) && bytes.IndexByte([]byte(" \t\r\n,:"), data[offset]) >= 0 {
		offset++
	}
	return offset
}

// tokenError points a syntax error at the start of the token that could not be read: the offsets of encoding/json's own errors differ between its implementations
func tokenError(dec *json.Decoder, data []byte, err error) error {
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &syntaxErr) && syntaxErr.Error() == "unexpected end of JSON input":
		return &SyntaxError{Offset: len(data), Message: "unexpected end of file"}
	case errors.As(err, &syntaxErr):
		return &SyntaxError{Offset: tokenStart(dec, data), Message: "invalid JSON: " + syntaxErr.Error()}
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return &SyntaxError{Offset: len(data), Message: "unexpected end of file"}
	}
	return &SyntaxError{Offset: tokenStart(dec, data), Message: err.Error()}
}

func parseValue(dec *json.Decoder, data []byte) (*node, error) {
	start := tokenStart(dec, data)
	token, err := dec.Token()
	if err != nil {
		return nil, tokenError(dec, data, err)
	}
	switch token := token.(type) {
	case json.Delim:
		switch token {
		case '{':
			obj := &node{kind: kindObject, pos: start}
			keys := map[string]bool{}
			for dec.More() {
				keyStart := tokenStart(dec, data)
				keyToken, err := dec.Token()
				if err != nil {
					return nil, tokenError(dec, data, err)
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, &SyntaxError{Offset: keyStart, Message: "expected a string key"}
				}
				if keys[key] {
					return nil, &SyntaxError{Offset: keyStart, Message: fmt.Sprintf("duplicate key %q", key)}
				}
				keys[key] = true
				val, err := parseValue(dec, data)
				if err != nil {
					return nil, err
				}
				obj.members = append(obj.members, member{key: key, keyPos: keyStart, val: val})
			}
			if _, err := dec.Token(); err != nil {
				return nil, tokenError(dec, data, err)
			}
			return obj, nil
		case '[':
			arr := &node{kind: kindArray, pos: start}
			for dec.More() {
				elem, err := parseValue(dec, data)
				if err != nil {
					return nil, err
				}
				arr.elems = append(arr.elems, elem)
			}
			if _, err := dec.Token(); err != nil {
				return nil, tokenError(dec, data, err)
			}
			return arr, nil
		}
		return nil, &SyntaxError{Offset: start, Message: fmt.Sprintf("unexpected %q", rune(token))}
	case string:
		return &node{kind: kindString, pos: start, str: token}, nil
	case json.Number:
		return &node{kind: kindNumber, pos: start, num: token}, nil
	case bool:
		return &node{kind: kindBool, pos: start, boolean: token}, nil
	case nil:
		return &node{kind: kindNull, pos: start}, nil
	}
	return nil, &SyntaxError{Offset: start, Message: "unexpected value"}
}
