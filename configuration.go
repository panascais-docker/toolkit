package toolkit

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type (
	Configuration map[string]string
)

var (
	keyRunPattern = regexp.MustCompile(`\d+|\D+`)
)

func (configuration Configuration) MarshalJSON() ([]byte, error) {
	return marshal(configuration)
}

func ReadConfiguration[Value any](path string) (map[string]Value, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var value map[string]Value
	if err := json.Unmarshal(content, &value); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	return value, nil
}

// WriteConfiguration writes value as JSON indented by four spaces with its keys in CompareKeys order.
func WriteConfiguration[Value any](path string, value map[string]Value) error {
	content, err := marshal(value)
	if err != nil {
		return err
	}

	var indented bytes.Buffer
	if err := json.Indent(&indented, content, "", "    "); err != nil {
		return err
	}

	indented.WriteByte('\n')

	return os.WriteFile(path, indented.Bytes(), 0o644)
}

func marshal[Value any](value map[string]Value) ([]byte, error) {
	var entries []string
	for _, key := range SortedKeys(value) {
		entry, err := json.Marshal(value[key])
		if err != nil {
			return nil, err
		}

		entries = append(entries, fmt.Sprintf("%q:%s", key, entry))
	}

	return []byte("{" + strings.Join(entries, ",") + "}"), nil
}

func SortedKeys[Value any](record map[string]Value) []string {
	return slices.SortedFunc(maps.Keys(record), CompareKeys)
}

// CompareKeys orders keys naturally, comparing runs of digits as numbers and placing names before numbers, so ubi9 sorts
// before ubi10 and 8.0 before 10.0.
func CompareKeys(left, right string) int {
	leftRuns, rightRuns := keyRunPattern.FindAllString(left, -1), keyRunPattern.FindAllString(right, -1)
	for index := range min(len(leftRuns), len(rightRuns)) {
		if order := compareRuns(leftRuns[index], rightRuns[index]); order != 0 {
			return order
		}
	}

	return cmp.Or(cmp.Compare(len(leftRuns), len(rightRuns)), strings.Compare(left, right))
}

func compareRuns(left, right string) int {
	leftNumber, leftErr := strconv.Atoi(left)
	rightNumber, rightErr := strconv.Atoi(right)

	switch {
	case leftErr == nil && rightErr == nil:
		return cmp.Or(cmp.Compare(leftNumber, rightNumber), strings.Compare(left, right))
	case leftErr == nil:
		return 1
	case rightErr == nil:
		return -1
	default:
		return strings.Compare(left, right)
	}
}
