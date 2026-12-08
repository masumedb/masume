package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/masumedb/masume/internal/app"
)

func parseParameterFields(raw string) ([]string, []string) {
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return nil, nil
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return nil, nil
	}
	names := []string{}
	values := []string{}
	for dec.More() {
		keyToken, keyErr := dec.Token()
		if keyErr != nil {
			return nil, nil
		}
		name, isString := keyToken.(string)
		if !isString {
			return nil, nil
		}
		var value any
		if valErr := dec.Decode(&value); valErr != nil && valErr != io.EOF {
			return nil, nil
		}
		names = append(names, name)
		values = append(values, formatParameterInputValue(value))
	}
	return names, values
}

func formatParameterInputValue(value any) string {
	switch held := value.(type) {
	case nil:
		return "null"
	case string:
		return held
	case json.Number:
		return held.String()
	case bool:
		return strconv.FormatBool(held)
	default:
		encoded, err := json.Marshal(held)
		if err != nil {
			return fmt.Sprint(held)
		}
		return string(encoded)
	}
}

func isJSONNumber(text string) bool {
	if text == "" {
		return false
	}
	first := text[0]
	if first != '-' && (first < '0' || first > '9') {
		return false
	}
	return json.Valid([]byte(text))
}

func coerceParameterValue(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	switch trimmed {
	case "null":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "{") {
		var parsed any
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err == nil {
			return parsed
		}
	}
	if isJSONNumber(trimmed) {
		return json.Number(trimmed)
	}
	return raw
}

func formatParameterJSON(names, values []string) string {
	var out strings.Builder
	out.WriteString("{\n")
	for at, name := range names {
		val := ""
		if at < len(values) {
			val = values[at]
		}
		keyBytes, _ := json.Marshal(name)
		valBytes, err := json.Marshal(coerceParameterValue(val))
		if err != nil {
			valBytes, _ = json.Marshal(val)
		}
		out.WriteString("  ")
		out.Write(keyBytes)
		out.WriteString(": ")
		out.Write(valBytes)
		if at+1 < len(names) {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("}")
	return out.String()
}

func focusParameterField(overlay *app.Overlay, target int) {
	if len(overlay.ParamNames) == 0 || overlay.ParamRaw {
		return
	}
	if overlay.Draft != nil && overlay.Field >= 0 && overlay.Field < len(overlay.ParamValues) {
		overlay.ParamValues[overlay.Field] = overlay.Draft.Text
	}
	overlay.Field = clamp(target, len(overlay.ParamNames))
	value := ""
	if overlay.Field < len(overlay.ParamValues) {
		value = overlay.ParamValues[overlay.Field]
	}
	overlay.Draft = app.NewEditorBuffer(value, len(value))
}

func toggleParameterMode(overlay *app.Overlay) {
	if len(overlay.ParamNames) == 0 {
		return
	}
	if !overlay.ParamRaw {
		if overlay.Draft != nil && overlay.Field >= 0 && overlay.Field < len(overlay.ParamValues) {
			overlay.ParamValues[overlay.Field] = overlay.Draft.Text
		}
		written := formatParameterJSON(overlay.ParamNames, overlay.ParamValues)
		overlay.ParamRaw = true
		overlay.Draft = app.NewEditorBuffer(written, len(written))
		overlay.ContentRows = max(strings.Count(written, "\n")+1, 3)
		return
	}
	if overlay.Draft != nil {
		if names, values := parseParameterFields(overlay.Draft.Text); len(names) > 0 {
			overlay.ParamNames = names
			overlay.ParamValues = values
		}
	}
	overlay.ParamRaw = false
	overlay.Field = clamp(overlay.Field, len(overlay.ParamNames))
	value := ""
	if overlay.Field < len(overlay.ParamValues) {
		value = overlay.ParamValues[overlay.Field]
	}
	overlay.Draft = app.NewEditorBuffer(value, len(value))
	overlay.ContentRows = max(len(overlay.ParamNames)+1, 3)
}
