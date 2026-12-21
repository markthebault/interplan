package server

import (
	"bytes"
	_ "embed"
	"html"
)

//go:embed assets/sdk.js
var sdkJS string

func injectSDK(data []byte, key string) []byte {
	script := buildSDKScript(key)
	idx, eofPrefix := scanHTMLForBodyClose(data)
	if idx < 0 {
		out := make([]byte, 0, len(data)+len(eofPrefix)+len(script))
		out = append(out, data...)
		out = append(out, eofPrefix...)
		out = append(out, script...)
		return out
	}
	out := make([]byte, 0, len(data)+len(script))
	out = append(out, data[:idx]...)
	out = append(out, script...)
	out = append(out, data[idx:]...)
	return out
}

// findBodyCloseIndex scans HTML bytes with a pure-Go HTML5-aware scanner that
// skips HTML comments, CDATA sections, raw-text/RCDATA elements (<script>,
// <style>, <textarea>, <title>, <xmp>, <iframe>, <noembed>, <noframes>,
// <plaintext>), inert <template> subtrees, self-closing <script/> inside <svg>,
// and quoted tag attributes, returning the byte offset of the last real closing
// </body> tag (case-insensitive) or -1 if none is present.
func findBodyCloseIndex(data []byte) int {
	idx, _ := scanHTMLForBodyClose(data)
	return idx
}

func scanHTMLForBodyClose(data []byte) (int, string) {
	lastIdx := -1
	eofPrefix := ""
	svgDepth := 0
	templateDepth := 0
	n := len(data)

	for i := 0; i < n; {
		lt := bytes.IndexByte(data[i:], '<')
		if lt < 0 {
			break
		}
		i += lt

		// HTML comment: <!-- ... -->
		if i+4 <= n && data[i+1] == '!' && data[i+2] == '-' && data[i+3] == '-' {
			if i+4 < n && data[i+4] == '>' {
				i += 5
				continue
			}
			if i+5 < n && data[i+4] == '-' && data[i+5] == '>' {
				i += 6
				continue
			}
			end := bytes.Index(data[i+4:], []byte("-->"))
			if end < 0 {
				eofPrefix = "-->"
				break
			}
			i = i + 4 + end + 3
			continue
		}

		// CDATA section: <![CDATA[ ... ]]>
		if i+9 <= n && asciiEqualFold(data[i:i+9], "<![cdata[") {
			end := bytes.Index(data[i+9:], []byte("]]>"))
			if end < 0 {
				break
			}
			i = i + 9 + end + 3
			continue
		}

		// Declaration or processing instruction: <!...> or <?...>
		if i+1 < n && (data[i+1] == '!' || data[i+1] == '?') {
			gt := bytes.IndexByte(data[i+2:], '>')
			if gt < 0 {
				break
			}
			i = i + 2 + gt + 1
			continue
		}

		// Closing tag: </name ...>
		if i+2 < n && data[i+1] == '/' {
			nameStart := i + 2
			j := nameStart
			for j < n && (isASCIIAlphaNum(data[j]) || data[j] == '-' || data[j] == ':') {
				j++
			}
			tagName := data[nameStart:j]
			if len(tagName) == 0 {
				i++
				continue
			}
			k := j
			for k < n && isHTMLSpace(data[k]) {
				k++
			}
			if k < n && data[k] == '>' {
				switch {
				case asciiEqualFold(tagName, "template"):
					if templateDepth > 0 {
						templateDepth--
					}
				case asciiEqualFold(tagName, "svg"):
					if svgDepth > 0 {
						svgDepth--
					}
				case asciiEqualFold(tagName, "body"):
					if templateDepth == 0 {
						lastIdx = i
					}
				}
				i = k + 1
				continue
			}
			// Advance past malformed closing tag to next '>'
			gt := bytes.IndexByte(data[k:], '>')
			if gt < 0 {
				break
			}
			i = k + gt + 1
			continue
		}

		// Opening tag: <name ...>
		if i+1 < n && isASCIILetter(data[i+1]) {
			nameStart := i + 1
			j := nameStart
			for j < n && (isASCIIAlphaNum(data[j]) || data[j] == '-' || data[j] == ':') {
				j++
			}
			tagName := data[nameStart:j]
			tagEnd, selfClosing := scanTagEnd(data, j)

			switch {
			case asciiEqualFold(tagName, "svg"):
				if !selfClosing {
					svgDepth++
				}
				i = tagEnd
				continue
			case asciiEqualFold(tagName, "template"):
				if !selfClosing {
					templateDepth++
				}
				i = tagEnd
				continue
			case asciiEqualFold(tagName, "plaintext"):
				// <plaintext> consumes all remaining bytes until EOF.
				return lastIdx, ""
			case asciiEqualFold(tagName, "script"):
				if svgDepth > 0 && selfClosing {
					i = tagEnd
					continue
				}
				next, closed := scanRawTextEnd(data, tagEnd, "script")
				if !closed {
					eofPrefix = "</script>"
					return lastIdx, eofPrefix
				}
				i = next
				continue
			case asciiEqualFold(tagName, "style"):
				if svgDepth > 0 && selfClosing {
					i = tagEnd
					continue
				}
				next, _ := scanRawTextEnd(data, tagEnd, "style")
				i = next
				continue
			case asciiEqualFold(tagName, "title"):
				if svgDepth > 0 && selfClosing {
					i = tagEnd
					continue
				}
				next, _ := scanRawTextEnd(data, tagEnd, "title")
				i = next
				continue
			case asciiEqualFold(tagName, "textarea"):
				next, _ := scanRawTextEnd(data, tagEnd, "textarea")
				i = next
				continue
			case asciiEqualFold(tagName, "xmp"):
				next, _ := scanRawTextEnd(data, tagEnd, "xmp")
				i = next
				continue
			case asciiEqualFold(tagName, "iframe"):
				next, _ := scanRawTextEnd(data, tagEnd, "iframe")
				i = next
				continue
			case asciiEqualFold(tagName, "noembed"):
				next, _ := scanRawTextEnd(data, tagEnd, "noembed")
				i = next
				continue
			case asciiEqualFold(tagName, "noframes"):
				next, _ := scanRawTextEnd(data, tagEnd, "noframes")
				i = next
				continue
			}

			i = tagEnd
			continue
		}

		// Stray '<' in text content
		i++
	}
	return lastIdx, eofPrefix
}

func scanTagEnd(data []byte, start int) (int, bool) {
	n := len(data)
	var quote byte
	prevWasUnquotedSlash := false
	for i := start; i < n; i++ {
		c := data[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				prevWasUnquotedSlash = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			prevWasUnquotedSlash = false
			continue
		}
		if c == '>' {
			return i + 1, prevWasUnquotedSlash
		}
		prevWasUnquotedSlash = (c == '/')
	}
	return n, false
}

func scanRawTextEnd(data []byte, start int, tag string) (int, bool) {
	n := len(data)
	tlen := len(tag)
	for i := start; i < n; {
		lt := bytes.IndexByte(data[i:], '<')
		if lt < 0 {
			return n, false
		}
		i += lt
		if i+2+tlen <= n && data[i+1] == '/' && asciiEqualFold(data[i+2:i+2+tlen], tag) {
			after := i + 2 + tlen
			if after == n {
				return n, false
			}
			c := data[after]
			if c == '>' {
				return after + 1, true
			}
			if isHTMLSpace(c) || c == '/' {
				gt := bytes.IndexByte(data[after:], '>')
				if gt < 0 {
					return n, false
				}
				return after + gt + 1, true
			}
		}
		i++
	}
	return n, false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIAlphaNum(b byte) bool {
	return isASCIILetter(b) || (b >= '0' && b <= '9')
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func asciiEqualFold(b []byte, lower string) bool {
	if len(b) != len(lower) {
		return false
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

func buildSDKScript(key string) []byte {
	var buf bytes.Buffer
	buf.Grow(len(sdkJS) + len(key) + 96)
	buf.WriteString(`<script data-interplan-sdk="true" data-interplan-key="`)
	buf.WriteString(html.EscapeString(key))
	buf.WriteString("\">\n")
	buf.WriteString(sdkJS)
	if len(sdkJS) == 0 || sdkJS[len(sdkJS)-1] != '\n' {
		buf.WriteByte('\n')
	}
	buf.WriteString(`</script>`)
	return buf.Bytes()
}
