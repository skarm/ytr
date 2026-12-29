package typed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

type unionChoice struct {
	Value any
	Kind  string
	Tags  []string
	Keys  []string
}

func marshalUnion(discriminator string, choices []unionChoice) ([]byte, error) {
	var selected *unionChoice

	for i := range choices {
		if reflect.ValueOf(choices[i].Value).IsNil() {
			continue
		}

		if selected != nil {
			return nil, errors.New("ytr/typed: more than one union variant selected")
		}

		selected = &choices[i]
	}

	if selected == nil {
		return []byte("null"), nil
	}

	data, err := json.Marshal(selected.Value)
	if err != nil {
		return nil, err
	}

	// A raw message can encode a different JSON kind than its chosen arm.
	// Preserve null for nil values and leave generic OneOrMany arms untyped.
	if kind := selected.Kind; kind != "" && kind != "any" && data[0] != 'n' && jsonKind(data[0]) != kind {
		return nil, fmt.Errorf("ytr/typed: expected %s for selected union variant", kind)
	}

	if err := checkDiscriminator(data, discriminator, selected.Tags); err != nil {
		return nil, err
	}

	return data, nil
}

func unmarshalUnion(data []byte, discriminator string, choices []unionChoice) error {
	data = bytes.Trim(data, " \t\r\n")
	if bytes.Equal(data, []byte("null")) {
		return nil
	}

	if !json.Valid(data) {
		return errors.New("ytr/typed: invalid union JSON")
	}

	kind := jsonKind(data[0])

	// Generated callers supply a fresh choice slice for this decode.
	// Compact it in place; no separate candidate buffer needs to escape.
	candidates := choices[:0]
	for _, choice := range choices {
		if choice.Kind == kind || choice.Kind == "any" {
			candidates = append(candidates, choice)
		}
	}

	choice, err := selectUnion(data, discriminator, candidates)
	if err != nil {
		return err
	}

	return decodeValueJSON(data, choice.Value)
}

func selectUnion(data []byte, discriminator string, candidates []unionChoice) (unionChoice, error) {
	if len(candidates) == 1 {
		return candidates[0], checkDiscriminator(data, discriminator, candidates[0].Tags)
	}

	if len(candidates) == 0 {
		return unionChoice{}, errors.New("ytr/typed: JSON type does not match union")
	}

	if discriminator != "" {
		return selectTaggedUnion(data, discriminator, candidates)
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return unionChoice{}, err
	}

	return selectObjectUnion(object, candidates)
}

func selectTaggedUnion(data []byte, discriminator string, candidates []unionChoice) (unionChoice, error) {
	tag, err := readDiscriminator(data, discriminator)
	if err != nil {
		return unionChoice{}, err
	}

	for _, choice := range candidates {
		if slices.Contains(choice.Tags, tag) {
			return choice, nil
		}
	}

	return unionChoice{}, fmt.Errorf("ytr/typed: unknown %s discriminator %q", discriminator, tag)
}

func readDiscriminator(data []byte, discriminator string) (string, error) {
	// Keep only the last exact tag. Other members are decoded by the selected arm.
	var rawTag json.RawMessage

	_, err := decodeOpenObject(data, func(key string, raw []byte) (bool, error) {
		if key == discriminator {
			rawTag = append(rawTag[:0], raw...)
			return true, nil
		}

		// encoding/json also matches struct fields case-insensitively. Reject
		// aliases that could override the exact key used to select a variant.
		if strings.EqualFold(key, discriminator) {
			return true, fmt.Errorf("ytr/typed: ambiguous %s discriminator field %q", discriminator, key)
		}

		return true, nil
	})
	if err != nil {
		return "", err
	}

	var tag string
	if err := json.Unmarshal(rawTag, &tag); err != nil {
		return "", err
	}

	return tag, nil
}

func selectObjectUnion(object map[string]json.RawMessage, candidates []unionChoice) (unionChoice, error) {
	// Prefer exact matches. Fall back to encoding/json's case folding only
	// when no distinguishing key matched any variant exactly.
	choice, score, ties := bestObjectMatch(object, candidates, false)
	if score == 0 {
		choice, _, ties = bestObjectMatch(object, candidates, true)
	}

	if ties != 1 {
		return unionChoice{}, errors.New("ytr/typed: ambiguous object union")
	}

	return choice, nil
}

func bestObjectMatch(object map[string]json.RawMessage, candidates []unionChoice, fold bool) (unionChoice, int, int) {
	var best unionChoice

	score, ties := -1, 0

	for _, candidate := range candidates {
		found := 0

		for _, key := range candidate.Keys {
			if _, ok := object[key]; ok || fold && hasFoldedKey(object, key) {
				found++
			}
		}

		if found > score {
			best, score, ties = candidate, found, 1
		} else if found == score {
			ties++
		}
	}

	return best, score, ties
}

func hasFoldedKey(object map[string]json.RawMessage, key string) bool {
	for name := range object {
		if strings.EqualFold(name, key) {
			return true
		}
	}

	return false
}

func checkDiscriminator(data []byte, discriminator string, tags []string) error {
	if discriminator == "" || len(tags) == 0 {
		return nil
	}

	tag, err := readDiscriminator(data, discriminator)
	if err != nil {
		return err
	}

	if !slices.Contains(tags, tag) {
		return fmt.Errorf("ytr/typed: invalid %s discriminator %q", discriminator, tag)
	}

	return nil
}

func jsonKind(first byte) string {
	switch first {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	default:
		return "number"
	}
}
