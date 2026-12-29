package check

import (
	"encoding/xml"
	"fmt"
	"strings"
)

func parseSparkle(data []byte) (Result, error) {
	items, err := parseSparkleItems(data)
	if err != nil {
		return Result{}, err
	}
	return items[0], nil
}

func parseSparkleItems(data []byte) ([]Result, error) {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	var items []Result
	var cur Result
	var publishedRaw string
	var inItem bool
	var textTarget *string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "item":
				inItem = true
				cur = Result{}
				publishedRaw = ""
			case "enclosure":
				if !inItem {
					continue
				}
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "url":
						cur.URL = a.Value
					case "shortVersionString":
						cur.Version = a.Value
					case "version":
						if cur.Version == "" {
							cur.Version = a.Value
						}
					}
				}
			case "shortVersionString":
				if inItem {
					textTarget = &cur.Version
				}
			case "version":
				if inItem && cur.Version == "" {
					textTarget = &cur.Version
				}
			case "pubDate":
				if inItem {
					textTarget = &publishedRaw
				}
			}
		case xml.CharData:
			if textTarget != nil {
				*textTarget = strings.TrimSpace(string(t))
			}
		case xml.EndElement:
			textTarget = nil
			if t.Name.Local == "item" && inItem {
				if cur.Version != "" {
					cur.PublishedAt = parsePublished(publishedRaw)
					items = append(items, cur)
				}
				inItem = false
			}
		}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("sparkle appcast has no versioned items")
	}
	return items, nil
}
