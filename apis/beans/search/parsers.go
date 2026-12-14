package search

import (
	"strings"
	"time"
)

func parseDateTime(value string) time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		time.RFC1123Z,
		time.RFC1123,
		time.DateOnly,
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func parseCommaSeparatedValues(value string) []string {
	if value != "" {
		items := make([]string, 0, len(value))
		for _, item := range strings.Split(value, ",") {
			item = strings.TrimSpace(item)
			if item != "" {
				items = append(items, item)
			}
		}
		return items
	}
	return nil
}

func firstString(value any) string {
	switch v := value.(type) {
	case string:
		if items := parseCommaSeparatedValues(v); len(items) > 0 {
			return items[0]
		}
	case []string:
		if len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func allStrings(value any) []string {
	switch v := value.(type) {
	case string:
		return parseCommaSeparatedValues(v)
	case []string:
		return v
	case []any:
		items := make([]string, 0, len(v))
		for _, item := range v {
			items = append(items, item.(string))
		}
		return items
	}
	return nil
}

func firstValidString(items ...string) string {
	for _, item := range items {
		if item != "" {
			return item
		}
	}
	return ""
}
