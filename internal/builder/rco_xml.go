package builder

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	rcoTagRx  = regexp.MustCompile(`(?i)<(Image|Sound)\b([^>]*)>`)
	rcoNameRx = regexp.MustCompile(`(?i)\bname="([^"]*)"`)
	rcoSrcRx  = regexp.MustCompile(`(?i)\bsrc="([^"]*)"`)
)

// PatchRCOXML updates `src` attributes on `<Image>` and `<Sound>` tags inside an RCOmage-dumped XML file
// whose `name` attribute matches entries in imageReplacements or soundReplacements.
// It modifies only matching tags in-place so RCOmage's original encoding (e.g. iso-8859-1),
// indentation, comments, and unrelated nodes remain untouched.
func PatchRCOXML(xmlPath string, imageReplacements map[string]string, soundReplacements map[string]string) (imgCount int, sndCount int, err error) {
	data, err := os.ReadFile(xmlPath)
	if err != nil {
		return 0, 0, fmt.Errorf("read RCOmage XML %q: %w", xmlPath, err)
	}

	patched, imgCount, sndCount := patchRCOXMLBytes(data, imageReplacements, soundReplacements)

	if err := os.WriteFile(xmlPath, patched, 0o644); err != nil {
		return 0, 0, fmt.Errorf("write patched RCOmage XML %q: %w", xmlPath, err)
	}
	return imgCount, sndCount, nil
}

func patchRCOXMLBytes(data []byte, imageReplacements map[string]string, soundReplacements map[string]string) ([]byte, int, int) {
	imgLookup := lowerKeyMap(imageReplacements)
	sndLookup := lowerKeyMap(soundReplacements)

	var imgCount, sndCount int

	result := rcoTagRx.ReplaceAllStringFunc(string(data), func(tag string) string {
		m := rcoTagRx.FindStringSubmatch(tag)
		if len(m) < 3 {
			return tag
		}
		kind := strings.ToLower(m[1])
		attrs := m[2]

		nm := rcoNameRx.FindStringSubmatch(attrs)
		if len(nm) < 2 {
			return tag
		}
		resName := strings.ToLower(strings.TrimSpace(nm[1]))

		var newSrc string
		var found bool
		if kind == "image" {
			newSrc, found = imgLookup[resName]
		} else {
			newSrc, found = sndLookup[resName]
		}
		if !found {
			return tag
		}

		escapedSrc := escapeXMLAttr(newSrc)
		var newAttrs string
		if rcoSrcRx.MatchString(attrs) {
			newAttrs = rcoSrcRx.ReplaceAllString(attrs, `src="`+escapedSrc+`"`)
		} else {
			trimmed := strings.TrimSuffix(attrs, "/")
			if strings.HasSuffix(attrs, "/") {
				newAttrs = trimmed + ` src="` + escapedSrc + `" /`
			} else {
				newAttrs = attrs + ` src="` + escapedSrc + `"`
			}
		}

		if kind == "image" {
			imgCount++
		} else {
			sndCount++
		}
		return "<" + m[1] + newAttrs + ">"
	})

	return []byte(result), imgCount, sndCount
}

func escapeXMLAttr(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		`"`, "&quot;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(s)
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
