package builder

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
)

// PatchRCOXML updates `src` attributes on `<Image>` and `<Sound>` tags inside an RCOmage-dumped XML file
// whose `name` attribute matches entries in imageReplacements or soundReplacements.
// Returns the number of replaced image entries and sound entries.
func PatchRCOXML(xmlPath string, imageReplacements map[string]string, soundReplacements map[string]string) (imgCount int, sndCount int, err error) {
	data, err := os.ReadFile(xmlPath)
	if err != nil {
		return 0, 0, fmt.Errorf("read RCOmage XML %q: %w", xmlPath, err)
	}

	patched, imgCount, sndCount, err := patchRCOXMLBytes(data, imageReplacements, soundReplacements)
	if err != nil {
		return 0, 0, fmt.Errorf("patch RCOmage XML %q: %w", xmlPath, err)
	}

	if err := os.WriteFile(xmlPath, patched, 0o644); err != nil {
		return 0, 0, fmt.Errorf("write patched RCOmage XML %q: %w", xmlPath, err)
	}
	return imgCount, sndCount, nil
}

func patchRCOXMLBytes(data []byte, imageReplacements map[string]string, soundReplacements map[string]string) ([]byte, int, int, error) {
	imgLookup := lowerKeyMap(imageReplacements)
	sndLookup := lowerKeyMap(soundReplacements)

	dec := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	enc := xml.NewEncoder(&out)

	var imgCount, sndCount int

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, 0, err
		}

		if start, ok := tok.(xml.StartElement); ok {
			tag := strings.ToLower(start.Name.Local)
			var lookup map[string]string
			switch tag {
			case "image":
				lookup = imgLookup
			case "sound":
				lookup = sndLookup
			}

			if lookup != nil {
				if name := getAttr(start.Attr, "name"); name != "" {
					if newSrc, found := lookup[strings.ToLower(name)]; found {
						setAttr(&start.Attr, "src", newSrc)
						if tag == "image" {
							imgCount++
						} else {
							sndCount++
						}
					}
				}
				tok = start
			}
		}

		if err := enc.EncodeToken(tok); err != nil {
			return nil, 0, 0, err
		}
	}

	if err := enc.Flush(); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), imgCount, sndCount, nil
}

func lowerKeyMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			out[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	return out
}

func getAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if strings.EqualFold(a.Name.Local, name) {
			return a.Value
		}
	}
	return ""
}

func setAttr(attrs *[]xml.Attr, name, value string) {
	for i := range *attrs {
		if strings.EqualFold((*attrs)[i].Name.Local, name) {
			(*attrs)[i].Value = value
			return
		}
	}
	*attrs = append(*attrs, xml.Attr{Name: xml.Name{Local: name}, Value: value})
}
