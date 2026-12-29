package typed

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"sync"
)

type openReader struct {
	input   bytes.Buffer
	decoder jsontext.Decoder
}

//nolint:gochecknoglobals // A decoder belongs exclusively to one decode until released.
var openReaders = sync.Pool{New: func() any { return new(openReader) }}

func (r *openReader) release() {
	// Drop all caller-owned bytes and depth-dependent scratch space.
	*r = openReader{}
	openReaders.Put(r)
}

// Read directly from the caller's bytes. Field decoders consume each value
// synchronously. Only retained extension data needs its own copy.
func decodeOpenObject(data []byte, field func(string, []byte) (bool, error)) (map[string]json.RawMessage, error) {
	reader, _ := openReaders.Get().(*openReader)
	defer reader.release()

	reader.input = *bytes.NewBuffer(data)
	decoder := &reader.decoder

	decoder.Reset(&reader.input, json.DefaultOptionsV1())

	token, err := decoder.ReadToken()
	if err != nil {
		return nil, err
	}

	var extra map[string]json.RawMessage

	switch token.Kind() {
	case '{':
		extra, err = decodeObjectFields(decoder, field)
		if err != nil {
			return nil, err
		}
	case 'n':
	default:
		return nil, errors.New("ytr/typed: expected object")
	}

	if _, err := decoder.ReadToken(); err != io.EOF {
		return nil, errors.New("ytr/typed: trailing JSON")
	}

	return extra, nil
}

func decodeObjectFields(decoder *jsontext.Decoder, field func(string, []byte) (bool, error)) (map[string]json.RawMessage, error) {
	var extra map[string]json.RawMessage

	for {
		token, err := decoder.ReadToken()
		if err != nil {
			return nil, err
		}

		if token.Kind() == '}' {
			return extra, nil
		}

		key := token.String()

		raw, err := decoder.ReadValue()
		if err != nil {
			return nil, err
		}

		handled, err := field(key, raw)
		if err != nil {
			return nil, err
		}

		if !handled {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}

			extra[key] = raw.Clone()
		}
	}
}

// Starting with the current value preserves duplicate-member semantics
// without making the whole DTO escape to the heap.
func decodeOpenField[T any](raw []byte, value T) (T, error) {
	// ReadValue already isolated a complete JSON value. Let SDK codecs
	// apply their own number handling without another streaming decoder.
	if codec, ok := any(&value).(json.Unmarshaler); ok {
		err := codec.UnmarshalJSON(raw)
		return value, err
	}

	err := decodeValueJSON(raw, &value)

	return value, err
}
