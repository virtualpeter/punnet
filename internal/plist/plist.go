package plist

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// Value is a decoded XML property list node.
type Value struct {
	Kind  string
	Text  string
	Dict  map[string]Value
	Array []Value
}

func Parse(data []byte) (Value, error) {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		tok, err := dec.Token()
		if err != nil {
			return Value{}, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "plist" {
			return parseValue(dec)
		}
	}
}

func parseValue(dec *xml.Decoder) (Value, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return Value{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return parseElement(dec, t)
		case xml.EndElement:
			if t.Name.Local == "plist" {
				return Value{}, fmt.Errorf("empty plist")
			}
		}
	}
}

func parseElement(dec *xml.Decoder, start xml.StartElement) (Value, error) {
	switch start.Name.Local {
	case "dict":
		return parseDict(dec)
	case "array":
		return parseArray(dec)
	case "string", "integer", "real", "date":
		text, err := readCharData(dec, start.Name.Local)
		return Value{Kind: start.Name.Local, Text: text}, err
	case "true":
		return Value{Kind: "true", Text: "true"}, skipUntilEnd(dec, "true")
	case "false":
		return Value{Kind: "false", Text: "false"}, skipUntilEnd(dec, "false")
	default:
		return Value{}, fmt.Errorf("unsupported plist element %s", start.Name.Local)
	}
}

func parseDict(dec *xml.Decoder) (Value, error) {
	out := Value{Kind: "dict", Dict: map[string]Value{}}
	var key string
	haveKey := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return Value{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "key" {
				text, err := readCharData(dec, "key")
				if err != nil {
					return Value{}, err
				}
				key = text
				haveKey = true
				continue
			}
			if !haveKey {
				return Value{}, fmt.Errorf("plist dict value without key")
			}
			val, err := parseElement(dec, t)
			if err != nil {
				return Value{}, err
			}
			out.Dict[key] = val
			haveKey = false
		case xml.EndElement:
			if t.Name.Local == "dict" {
				return out, nil
			}
		}
	}
}

func parseArray(dec *xml.Decoder) (Value, error) {
	out := Value{Kind: "array"}
	for {
		tok, err := dec.Token()
		if err != nil {
			return Value{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			val, err := parseElement(dec, t)
			if err != nil {
				return Value{}, err
			}
			out.Array = append(out.Array, val)
		case xml.EndElement:
			if t.Name.Local == "array" {
				return out, nil
			}
		}
	}
}

func readCharData(dec *xml.Decoder, end string) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			if t.Name.Local == end {
				return strings.TrimSpace(b.String()), nil
			}
		case xml.StartElement:
			return "", fmt.Errorf("unexpected <%s> in <%s>", t.Name.Local, end)
		}
	}
}

func skipUntilEnd(dec *xml.Decoder, end string) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			if err == io.EOF {
				return fmt.Errorf("missing </%s>", end)
			}
			return err
		}
		if t, ok := tok.(xml.EndElement); ok && t.Name.Local == end {
			return nil
		}
	}
}

func (v Value) String(key string) string {
	if v.Kind != "dict" {
		return ""
	}
	return v.Dict[key].Text
}
