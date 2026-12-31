package imaging

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MWGFaceRegion represents a tagged face region parsed from MWG-RS XMP metadata
// (Lightroom, digiKam, Picasa, Apple Photos XMP sidecars).
type MWGFaceRegion struct {
	Name string
	Type string // typically "Face"
	// Center & size in normalized [0..1] coordinates (oriented after OrientRegionInfo).
	X, Y, W, H float64
	// Bounding box corners in normalized [0..1] coordinates.
	X1, Y1, X2, Y2 float32
}

// OrientRegionInfo transforms MWG-RS normalized center-based face regions to
// match the post-EXIF-orientation display coordinates across all 8 EXIF
// orientations (ported directly from Immich metadata.service.ts).
func OrientRegionInfo(regions []MWGFaceRegion, orientation int) []MWGFaceRegion {
	out := make([]MWGFaceRegion, len(regions))
	sidewards := orientation >= 5 && orientation <= 8
	for i, r := range regions {
		x, y, w, h := r.X, r.Y, r.W, r.H
		switch orientation {
		case 2: // MirrorHorizontal
			x = 1 - x
		case 3: // Rotate180
			x, y = 1-x, 1-y
		case 4: // MirrorVertical
			y = 1 - y
		case 5: // MirrorHorizontalRotate270CW (Transpose)
			x, y = y, x
		case 6: // Rotate90CW
			x, y = 1-y, x
		case 7: // MirrorHorizontalRotate90CW (Transverse)
			x, y = 1-y, 1-x
		case 8: // Rotate270CW
			x, y = y, 1-x
		}
		if sidewards {
			w, h = h, w
		}
		r.X, r.Y, r.W, r.H = x, y, w, h
		r.X1 = float32(clamp01(x - w/2))
		r.Y1 = float32(clamp01(y - h/2))
		r.X2 = float32(clamp01(x + w/2))
		r.Y2 = float32(clamp01(y + h/2))
		out[i] = r
	}
	return out
}

// ParseMWGFaces extracts MWG-RS face regions from an XMP packet or sidecar file
// and applies EXIF orientation normalization via OrientRegionInfo.
func ParseMWGFaces(xmp []byte, orientation int) []MWGFaceRegion {
	if len(xmp) == 0 || !bytes.Contains(xmp, []byte("RegionList")) {
		return nil
	}
	dec := xml.NewDecoder(bytes.NewReader(xmp))
	dec.Strict = false

	var regions []MWGFaceRegion
	inRegionList := false
	inItem := false
	var cur MWGFaceRegion
	var textTarget string

	parseAttrFloat := func(v string) (float64, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := t.Name.Local
			if local == "RegionList" {
				inRegionList = true
				continue
			}
			if !inRegionList {
				continue
			}
			if local == "li" {
				inItem = true
				cur = MWGFaceRegion{}
			}
			if !inItem {
				continue
			}
			// Handle attributes on Description or Area elements.
			for _, attr := range t.Attr {
				switch attr.Name.Local {
				case "Name":
					if v := strings.TrimSpace(attr.Value); v != "" {
						cur.Name = v
					}
				case "Type":
					if v := strings.TrimSpace(attr.Value); v != "" {
						cur.Type = v
					}
				case "x":
					if f, ok := parseAttrFloat(attr.Value); ok {
						cur.X = f
					}
				case "y":
					if f, ok := parseAttrFloat(attr.Value); ok {
						cur.Y = f
					}
				case "w":
					if f, ok := parseAttrFloat(attr.Value); ok {
						cur.W = f
					}
				case "h":
					if f, ok := parseAttrFloat(attr.Value); ok {
						cur.H = f
					}
				}
			}
			switch local {
			case "Name", "Type", "x", "y", "w", "h":
				textTarget = local
			}
		case xml.CharData:
			if !inItem || textTarget == "" {
				continue
			}
			val := strings.TrimSpace(string(t))
			if val == "" {
				continue
			}
			switch textTarget {
			case "Name":
				cur.Name = val
			case "Type":
				cur.Type = val
			case "x":
				if f, ok := parseAttrFloat(val); ok {
					cur.X = f
				}
			case "y":
				if f, ok := parseAttrFloat(val); ok {
					cur.Y = f
				}
			case "w":
				if f, ok := parseAttrFloat(val); ok {
					cur.W = f
				}
			case "h":
				if f, ok := parseAttrFloat(val); ok {
					cur.H = f
				}
			}
		case xml.EndElement:
			local := t.Name.Local
			if local == textTarget {
				textTarget = ""
			}
			if local == "li" && inItem {
				inItem = false
				if cur.Name != "" && cur.W > 0 && cur.H > 0 && (cur.Type == "" || strings.EqualFold(cur.Type, "Face")) {
					regions = append(regions, cur)
				}
			} else if local == "RegionList" {
				inRegionList = false
			}
		}
	}
	if len(regions) == 0 {
		return nil
	}
	return OrientRegionInfo(regions, orientation)
}

// SidecarFields holds editable photo metadata to write non-destructively into
// an Adobe/MWG-compatible .xmp sidecar file.
type SidecarFields struct {
	Description        *string
	TakenAt            *time.Time
	LocalOffsetMinutes int
	Latitude           *float64
	Longitude          *float64
	Rating             *int
	Tags               []string // flat tags -> dc:subject
	HierarchicalTags   []string // slash-delimited paths -> lr:hierarchicalSubject (using '|')
	WriteTags          bool
}

var (
	reDescBlock = regexp.MustCompile(`(?s)<dc:description>.*?</dc:description>`)
	reSubjBlock = regexp.MustCompile(`(?s)<dc:subject>.*?</dc:subject>`)
	reHierBlock = regexp.MustCompile(`(?s)<lr:hierarchicalSubject>.*?</lr:hierarchicalSubject>`)
	reRateAttr  = regexp.MustCompile(`\s+xmp:Rating="[^"]*"`)
	reDateAttr  = regexp.MustCompile(`\s+exif:DateTimeOriginal="[^"]*"`)
	reCDateAttr = regexp.MustCompile(`\s+xmp:CreateDate="[^"]*"`)
	reLatAttr   = regexp.MustCompile(`\s+exif:GPSLatitude="[^"]*"`)
	reLonAttr   = regexp.MustCompile(`\s+exif:GPSLongitude="[^"]*"`)
)

// WriteXMPSidecar creates or non-destructively updates an XMP sidecar packet
// with the fields specified in SidecarFields, preserving any unknown XMP
// elements or namespaces present in existing.
func WriteXMPSidecar(existing []byte, fields SidecarFields) ([]byte, error) {
	doc := strings.TrimSpace(string(existing))
	if doc == "" || !strings.Contains(doc, "<rdf:Description") {
		doc = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/" x:xmptk="Mavio Photos">
 <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
  <rdf:Description rdf:about=""
    xmlns:dc="http://purl.org/dc/elements/1.1/"
    xmlns:xmp="http://ns.adobe.com/xap/1.0/"
    xmlns:exif="http://ns.adobe.com/exif/1.0/"
    xmlns:lr="http://ns.adobe.com/lightroom/1.0/">
  </rdf:Description>
 </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`
	}

	// Ensure required namespace declarations exist on rdf:Description.
	nsDecls := []struct{ prefix, uri string }{
		{"xmlns:dc", "http://purl.org/dc/elements/1.1/"},
		{"xmlns:xmp", "http://ns.adobe.com/xap/1.0/"},
		{"xmlns:exif", "http://ns.adobe.com/exif/1.0/"},
		{"xmlns:lr", "http://ns.adobe.com/lightroom/1.0/"},
	}

	// Normalize self-closing <rdf:Description ... /> to paired tags so child elements can be inserted.
	descStart := strings.Index(doc, "<rdf:Description")
	if descStart < 0 {
		return nil, fmt.Errorf("imaging: invalid XMP packet (missing rdf:Description)")
	}
	descTagEnd := strings.Index(doc[descStart:], ">")
	if descTagEnd < 0 {
		return nil, fmt.Errorf("imaging: malformed rdf:Description tag")
	}
	descTagEnd += descStart
	if descTagEnd > descStart && doc[descTagEnd-1] == '/' {
		doc = doc[:descTagEnd-1] + ">\n  </rdf:Description>" + doc[descTagEnd+1:]
		descTagEnd--
	}

	openTag := doc[descStart:descTagEnd]
	for _, ns := range nsDecls {
		if !strings.Contains(openTag, ns.prefix+"=") {
			openTag += fmt.Sprintf(` %s="%s"`, ns.prefix, ns.uri)
		}
	}

	if fields.Rating != nil {
		openTag = reRateAttr.ReplaceAllString(openTag, "")
		openTag += fmt.Sprintf(` xmp:Rating="%d"`, *fields.Rating)
	}
	if fields.TakenAt != nil && !fields.TakenAt.IsZero() {
		loc := time.FixedZone("", fields.LocalOffsetMinutes*60)
		iso := fields.TakenAt.In(loc).Format("2006-01-02T15:04:05-07:00")
		openTag = reDateAttr.ReplaceAllString(openTag, "")
		openTag = reCDateAttr.ReplaceAllString(openTag, "")
		openTag += fmt.Sprintf(` exif:DateTimeOriginal="%s" xmp:CreateDate="%s"`, iso, iso)
	}
	if fields.Latitude != nil && fields.Longitude != nil {
		openTag = reLatAttr.ReplaceAllString(openTag, "")
		openTag = reLonAttr.ReplaceAllString(openTag, "")
		openTag += fmt.Sprintf(` exif:GPSLatitude="%s" exif:GPSLongitude="%s"`,
			formatXMPGPS(*fields.Latitude, 'N', 'S'),
			formatXMPGPS(*fields.Longitude, 'E', 'W'),
		)
	}

	doc = doc[:descStart] + openTag + doc[descTagEnd:]

	closeIdx := strings.LastIndex(doc, "</rdf:Description>")
	if closeIdx < 0 {
		return nil, fmt.Errorf("imaging: missing </rdf:Description>")
	}
	bodyStart := strings.Index(doc[descStart:], ">") + descStart + 1
	body := doc[bodyStart:closeIdx]

	if fields.Description != nil {
		body = reDescBlock.ReplaceAllString(body, "")
		if *fields.Description != "" {
			body += fmt.Sprintf("\n   <dc:description><rdf:Alt><rdf:li xml:lang=\"x-default\">%s</rdf:li></rdf:Alt></dc:description>",
				xmlEscape(*fields.Description))
		}
	}
	if fields.WriteTags {
		body = reSubjBlock.ReplaceAllString(body, "")
		body = reHierBlock.ReplaceAllString(body, "")
		if len(fields.Tags) > 0 {
			var sb strings.Builder
			sb.WriteString("\n   <dc:subject><rdf:Bag>")
			for _, t := range fields.Tags {
				if s := strings.TrimSpace(t); s != "" {
					sb.WriteString("<rdf:li>")
					sb.WriteString(xmlEscape(s))
					sb.WriteString("</rdf:li>")
				}
			}
			sb.WriteString("</rdf:Bag></dc:subject>")
			body += sb.String()
		}
		if len(fields.HierarchicalTags) > 0 {
			var sb strings.Builder
			sb.WriteString("\n   <lr:hierarchicalSubject><rdf:Bag>")
			for _, t := range fields.HierarchicalTags {
				if s := strings.TrimSpace(t); s != "" {
					pipe := strings.ReplaceAll(s, "/", "|")
					sb.WriteString("<rdf:li>")
					sb.WriteString(xmlEscape(pipe))
					sb.WriteString("</rdf:li>")
				}
			}
			sb.WriteString("</rdf:Bag></lr:hierarchicalSubject>")
			body += sb.String()
		}
	}

	out := doc[:bodyStart] + strings.TrimRight(body, " \t\r\n") + "\n  " + doc[closeIdx:]
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out), nil
}

func formatXMPGPS(coord float64, posRef, negRef byte) string {
	ref := posRef
	if coord < 0 {
		ref = negRef
		coord = -coord
	}
	deg := int(math.Floor(coord))
	mins := (coord - float64(deg)) * 60.0
	return fmt.Sprintf("%d,%.6f%c", deg, mins, ref)
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ValidateXML verifies that raw XMP bytes are well-formed XML.
func ValidateXML(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
