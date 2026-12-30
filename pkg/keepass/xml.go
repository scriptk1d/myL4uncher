/**
 * @file xml.go
 * @brief Document-order KDBX 3.1/4.x zero-copy XML parser, pooled GZip codec, and fast serializer
 *        preserving protected stream offsets.
 * @license MIT NO Anthropic License
 */
package keepass

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// kdbxEpochUnix is Unix seconds for 0001-01-01 00:00:00 UTC used by KDBX 4 Base64 int64-LE timestamps.
var kdbxEpochUnix = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

var (
	gzipWriterPool = sync.Pool{
		New: func() any {
			return gzip.NewWriter(io.Discard)
		},
	}
	gzipReaderPool sync.Pool
)

func trimASCIIBytes(b []byte) []byte {
	start := 0
	for start < len(b) {
		c := b[start]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
		start++
	}
	end := len(b)
	for end > start {
		c := b[end-1]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
		end--
	}
	return b[start:end]
}

func parseKDBXTimeBytes(raw []byte) time.Time {
	b := trimASCIIBytes(raw)
	if len(b) == 0 {
		return time.Time{}
	}
	// Fast path: KDBX 4.x Base64-encoded 8-byte little-endian int64 seconds (12 Base64 chars).
	if len(b) == 12 && b[4] != '-' {
		var dec [9]byte
		if n, err := base64.StdEncoding.Decode(dec[:], b); err == nil && n == 8 {
			secs := int64(binary.LittleEndian.Uint64(dec[:8]))
			return time.Unix(kdbxEpochUnix+secs, 0).UTC()
		}
	}
	return parseKDBXTime(string(b))
}

func parseKDBXTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	// Check KDBX 4 Base64 timestamp first to avoid constructing *time.ParseError on every KDBX 4 field.
	if len(s) < 19 || s[4] != '-' {
		clean := s
		if strings.ContainsAny(s, " \t\r\n") {
			clean = stripWhitespace(s)
		}
		if len(clean) == 12 {
			var dec [9]byte
			if n, err := base64.StdEncoding.Decode(dec[:], []byte(clean)); err == nil && n == 8 {
				secs := int64(binary.LittleEndian.Uint64(dec[:8]))
				return time.Unix(kdbxEpochUnix+secs, 0).UTC()
			}
		}
	}
	// KDBX 3.1 ISO-8601 timestamp.
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return t.UTC()
	}
	if b, err := base64.StdEncoding.DecodeString(stripWhitespace(s)); err == nil && len(b) == 8 {
		secs := int64(binary.LittleEndian.Uint64(b))
		return time.Unix(kdbxEpochUnix+secs, 0).UTC()
	}
	return time.Time{}
}

func appendKDBX4TimeBase64(dst []byte, t time.Time) []byte {
	if t.IsZero() {
		t = time.Now().UTC()
	} else {
		t = t.UTC()
	}
	secs := t.Unix() - kdbxEpochUnix
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(secs))
	var enc [12]byte
	base64.StdEncoding.Encode(enc[:], b[:])
	return append(dst, enc[:]...)
}

func formatKDBXTime(t time.Time, v4 bool) string {
	if t.IsZero() {
		t = time.Now().UTC()
	}
	t = t.UTC()
	if !v4 {
		return t.Format(time.RFC3339)
	}
	var enc [12]byte
	secs := t.Unix() - kdbxEpochUnix
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(secs))
	base64.StdEncoding.Encode(enc[:], b[:])
	return string(enc[:])
}

func isXMLTrueBytes(raw []byte) bool {
	b := trimASCIIBytes(raw)
	if len(b) == 1 && b[0] == '1' {
		return true
	}
	return len(b) == 4 &&
		(b[0] == 't' || b[0] == 'T') &&
		(b[1] == 'r' || b[1] == 'R') &&
		(b[2] == 'u' || b[2] == 'U') &&
		(b[3] == 'e' || b[3] == 'E')
}

func isXMLTrue(raw string) bool {
	return isXMLTrueBytes([]byte(raw))
}

func internFieldKey(b []byte) string {
	switch string(b) {
	case "Title":
		return "Title"
	case "UserName":
		return "UserName"
	case "Password":
		return "Password"
	case "URL":
		return "URL"
	case "Notes":
		return "Notes"
	case "otp":
		return "otp"
	default:
		return string(b)
	}
}

func parseUUIDBase64Bytes(raw []byte) (UUID, error) {
	b := trimASCIIBytes(raw)
	if len(b) == 24 {
		var dec [18]byte
		if n, err := base64.StdEncoding.Decode(dec[:], b); err == nil && n == 16 {
			var u UUID
			copy(u[:], dec[:16])
			return u, nil
		}
	}
	return ParseUUIDBase64(stripWhitespace(string(b)))
}

func parseIntBytes(raw []byte) (int, bool) {
	b := trimASCIIBytes(raw)
	if len(b) == 0 {
		return 0, false
	}
	neg := false
	i := 0
	if b[0] == '-' {
		neg = true
		i++
	} else if b[0] == '+' {
		i++
	}
	if i >= len(b) {
		return 0, false
	}
	n := 0
	for ; i < len(b); i++ {
		c := b[i]
		if c < '0' || c > '9' {
			v, err := strconv.Atoi(string(b))
			return v, err == nil
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, true
}

func unescapeXMLBytesToString(b []byte, internKey bool) string {
	hasAmp := bytes.IndexByte(b, '&') >= 0
	hasCR := bytes.IndexByte(b, '\r') >= 0
	if !hasAmp && !hasCR {
		if internKey {
			return internFieldKey(b)
		}
		return string(b)
	}
	s := string(b)
	if hasCR {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	if hasAmp {
		s = html.UnescapeString(s)
	}
	return s
}

func decodeBase64StripWSInto(dst, src []byte) ([]byte, error) {
	needLen := base64.StdEncoding.DecodedLen(len(src))
	if cap(dst) < needLen {
		dst = make([]byte, needLen)
	} else {
		dst = dst[:needLen]
	}
	if bytes.IndexAny(src, " \t\r\n") < 0 {
		n, err := base64.StdEncoding.Decode(dst, src)
		if err != nil {
			return nil, err
		}
		return dst[:n], nil
	}
	clean := make([]byte, 0, len(src))
	for _, c := range src {
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			clean = append(clean, c)
		}
	}
	n, err := base64.StdEncoding.Decode(dst, clean)
	if err != nil {
		return nil, err
	}
	return dst[:n], nil
}

// parseKDBXPayload decodes a KDBX XML document while XORing every <Value Protected="True">
// element strictly in document order (including inside <History>) so the inner stream never drifts.
func parseKDBXPayload(xmlData []byte, innerStream *innerStreamCipher, innerBins []Attachment, header HeaderInfo) (*Database, error) {
	trimmed := bytes.TrimPrefix(xmlData, []byte{0xef, 0xbb, 0xbf})
	if !bytes.Contains(trimmed, []byte("<!DOCTYPE")) && !bytes.Contains(trimmed, []byte("<!ENTITY")) {
		if db, ok, err := parseKDBXPayloadFast(trimmed, innerStream, innerBins, header); err != nil {
			return nil, err
		} else if ok {
			return db, nil
		}
	}
	return parseKDBXPayloadStdXML(xmlData, innerStream, innerBins, header)
}

func localXMLName(raw []byte) []byte {
	if idx := bytes.IndexByte(raw, ':'); idx >= 0 {
		return raw[idx+1:]
	}
	return raw
}

func findXMLAttrFast(attrBytes []byte, wantName string) ([]byte, bool) {
	i := 0
	n := len(attrBytes)
	for i < n {
		for i < n && (attrBytes[i] == ' ' || attrBytes[i] == '\t' || attrBytes[i] == '\r' || attrBytes[i] == '\n') {
			i++
		}
		if i >= n {
			break
		}
		nameStart := i
		for i < n && attrBytes[i] != '=' && attrBytes[i] != ' ' && attrBytes[i] != '\t' && attrBytes[i] != '\r' && attrBytes[i] != '\n' {
			i++
		}
		nameSlice := localXMLName(attrBytes[nameStart:i])
		for i < n && (attrBytes[i] == ' ' || attrBytes[i] == '\t' || attrBytes[i] == '\r' || attrBytes[i] == '\n') {
			i++
		}
		if i >= n || attrBytes[i] != '=' {
			continue
		}
		i++
		for i < n && (attrBytes[i] == ' ' || attrBytes[i] == '\t' || attrBytes[i] == '\r' || attrBytes[i] == '\n') {
			i++
		}
		if i >= n || (attrBytes[i] != '"' && attrBytes[i] != '\'') {
			return nil, false
		}
		quote := attrBytes[i]
		i++
		valStart := i
		for i < n && attrBytes[i] != quote {
			i++
		}
		if i >= n {
			return nil, false
		}
		valSlice := attrBytes[valStart:i]
		i++
		if strings.EqualFold(string(nameSlice), wantName) {
			return valSlice, true
		}
	}
	return nil, false
}

// parseKDBXPayloadFast is a zero-token-allocation streaming KDBX XML parser.
// It returns (nil, false, nil) if it encounters unexpected syntax so callers can fall back cleanly.
func parseKDBXPayloadFast(xmlData []byte, innerStream *innerStreamCipher, innerBins []Attachment, header HeaderInfo) (*Database, bool, error) {
	db := &Database{
		Header:     header,
		CustomData: make(map[string]string),
	}
	var metaBins map[int]Attachment

	type ctxKind uint8
	const (
		ctxNone ctxKind = iota
		ctxMeta
		ctxMetaBinaries
		ctxGroup
		ctxEntry
		ctxHistory
		ctxString
		ctxBinary
		ctxTimes
		ctxCustomData
		ctxCustomItem
	)

	var stackBuf [24]ctxKind
	stack := stackBuf[:0]
	var cdParentBuf [8]ctxKind
	customDataParents := cdParentBuf[:0]
	var groupStackBuf [16]*Group
	groupStack := groupStackBuf[:0]
	var entryStackBuf [4]*Entry
	entryStack := entryStackBuf[:0]
	var inHistory bool

	var curField StringField
	var curBinName string
	var curBinRef int
	var curBinHasRef bool
	var curMetaBinID int
	var curMetaBinComp bool
	var curCustomKey, curCustomVal string
	var curValueProtected bool

	var textScratch []byte
	var protScratch []byte
	textStart := -1
	useScratch := false

	topCtx := func() ctxKind {
		if len(stack) == 0 {
			return ctxNone
		}
		return stack[len(stack)-1]
	}

	onStartTag := func(name, attrs []byte) {
		textStart = -1
		useScratch = false
		textScratch = textScratch[:0]

		if string(name) == "Value" {
			if pVal, ok := findXMLAttrFast(attrs, "Protected"); ok {
				curValueProtected = isXMLTrueBytes(pVal)
			} else {
				curValueProtected = false
			}
			if topCtx() == ctxBinary {
				if refRaw, ok := findXMLAttrFast(attrs, "Ref"); ok {
					if ref, okInt := parseIntBytes(refRaw); okInt {
						curBinRef = ref
						curBinHasRef = true
					}
				}
			}
			return
		}

		switch string(name) {
		case "Meta":
			stack = append(stack, ctxMeta)
		case "Binaries":
			if topCtx() == ctxMeta {
				stack = append(stack, ctxMetaBinaries)
			} else {
				stack = append(stack, ctxNone)
			}
		case "Binary":
			if topCtx() == ctxMetaBinaries {
				if idRaw, ok := findXMLAttrFast(attrs, "ID"); ok {
					curMetaBinID, _ = parseIntBytes(idRaw)
				} else {
					curMetaBinID = 0
				}
				if compRaw, ok := findXMLAttrFast(attrs, "Compressed"); ok {
					curMetaBinComp = isXMLTrueBytes(compRaw)
				} else {
					curMetaBinComp = false
				}
				stack = append(stack, ctxBinary)
			} else if topCtx() == ctxEntry {
				curBinName = ""
				curBinRef = 0
				curBinHasRef = false
				stack = append(stack, ctxBinary)
			} else {
				stack = append(stack, ctxNone)
			}
		case "Group":
			g := &Group{IsExpanded: true}
			groupStack = append(groupStack, g)
			stack = append(stack, ctxGroup)
		case "Entry":
			e := &Entry{
				Fields:     make(map[string]StringField, 6),
				FieldOrder: make([]string, 0, 6),
			}
			entryStack = append(entryStack, e)
			stack = append(stack, ctxEntry)
		case "History":
			inHistory = true
			stack = append(stack, ctxHistory)
		case "String":
			curField = StringField{}
			stack = append(stack, ctxString)
		case "Times":
			stack = append(stack, ctxTimes)
		case "CustomData":
			customDataParents = append(customDataParents, topCtx())
			stack = append(stack, ctxCustomData)
		case "Item":
			if topCtx() == ctxCustomData {
				curCustomKey, curCustomVal = "", ""
				stack = append(stack, ctxCustomItem)
			} else {
				stack = append(stack, ctxNone)
			}
		}
	}

	onEndTag := func(name, rawText []byte) error {
		sName := string(name)
		if sName == "Value" {
			var val string
			if curValueProtected {
				dec, err := decodeBase64StripWSInto(protScratch, rawText)
				if err != nil {
					return fmt.Errorf("keepass: decode protected Value Base64: %w", err)
				}
				protScratch = dec
				innerStream.XOR(dec)
				val = string(dec)
			} else if topCtx() == ctxString || topCtx() == ctxCustomItem {
				val = unescapeXMLBytesToString(rawText, false)
			}
			switch topCtx() {
			case ctxString:
				curField.Value = val
				curField.Protected = curValueProtected
			case ctxCustomItem:
				curCustomVal = val
			case ctxBinary:
				if curBinHasRef && len(entryStack) > 0 {
					e := entryStack[len(entryStack)-1]
					var att Attachment
					att.Name = curBinName
					if curBinRef >= 0 && curBinRef < len(innerBins) {
						att.Data = append([]byte(nil), innerBins[curBinRef].Data...)
						att.Protected = innerBins[curBinRef].Protected
					} else if metaBins != nil {
						if mb, ok := metaBins[curBinRef]; ok {
							att.Data = append([]byte(nil), mb.Data...)
							att.Protected = mb.Protected
						}
					}
					e.Attachments = append(e.Attachments, att)
				}
			}
			curValueProtected = false
			return nil
		}

		switch sName {
		case "String":
			if len(entryStack) > 0 && curField.Key != "" {
				e := entryStack[len(entryStack)-1]
				if _, exists := e.Fields[curField.Key]; !exists {
					e.FieldOrder = append(e.FieldOrder, curField.Key)
				}
				e.Fields[curField.Key] = curField
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Key":
			tc := topCtx()
			if tc == ctxString {
				curField.Key = unescapeXMLBytesToString(rawText, true)
			} else if tc == ctxBinary {
				curBinName = unescapeXMLBytesToString(rawText, false)
			} else if tc == ctxCustomItem {
				curCustomKey = unescapeXMLBytesToString(rawText, false)
			}
		case "UUID":
			if u, err := parseUUIDBase64Bytes(rawText); err == nil {
				if topCtx() == ctxEntry && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].UUID = u
				} else if topCtx() == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].UUID = u
				}
			}
		case "IconID":
			if id, ok := parseIntBytes(rawText); ok {
				if topCtx() == ctxEntry && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].IconID = id
				} else if topCtx() == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].IconID = id
				}
			}
		case "CreationTime":
			if topCtx() == ctxTimes {
				tm := parseKDBXTimeBytes(rawText)
				if len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].CreatedAt = tm
				} else if len(stack) >= 2 && stack[len(stack)-2] == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].CreatedAt = tm
				}
			}
		case "LastModificationTime":
			if topCtx() == ctxTimes {
				tm := parseKDBXTimeBytes(rawText)
				if len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].UpdatedAt = tm
				} else if len(stack) >= 2 && stack[len(stack)-2] == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].UpdatedAt = tm
				}
			}
		case "LastAccessTime":
			if topCtx() == ctxTimes && len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
				entryStack[len(entryStack)-1].LastAccessed = parseKDBXTimeBytes(rawText)
			}
		case "Tags":
			if topCtx() == ctxEntry && len(entryStack) > 0 && len(trimASCIIBytes(rawText)) > 0 {
				text := unescapeXMLBytesToString(rawText, false)
				parts := strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == ',' })
				var tags []string
				for _, p := range parts {
					if tp := strings.TrimSpace(p); tp != "" {
						tags = append(tags, tp)
					}
				}
				entryStack[len(entryStack)-1].Tags = tags
			}
		case "Times":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Entry":
			if len(entryStack) > 0 {
				finished := entryStack[len(entryStack)-1]
				entryStack = entryStack[:len(entryStack)-1]
				if inHistory && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].History = append(entryStack[len(entryStack)-1].History, *finished)
				} else if len(groupStack) > 0 {
					groupStack[len(groupStack)-1].Entries = append(groupStack[len(groupStack)-1].Entries, finished)
				}
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Group":
			if len(groupStack) > 0 {
				finished := groupStack[len(groupStack)-1]
				groupStack = groupStack[:len(groupStack)-1]
				if len(groupStack) > 0 {
					groupStack[len(groupStack)-1].Groups = append(groupStack[len(groupStack)-1].Groups, finished)
				} else {
					db.Root = finished
				}
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Name":
			if topCtx() == ctxGroup && len(groupStack) > 0 {
				groupStack[len(groupStack)-1].Name = unescapeXMLBytesToString(rawText, false)
			}
		case "Notes":
			if topCtx() == ctxGroup && len(groupStack) > 0 {
				groupStack[len(groupStack)-1].Notes = unescapeXMLBytesToString(rawText, false)
			}
		case "IsExpanded":
			if topCtx() == ctxGroup && len(groupStack) > 0 {
				groupStack[len(groupStack)-1].IsExpanded = isXMLTrueBytes(rawText)
			}
		case "History":
			inHistory = false
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Generator":
			if topCtx() == ctxMeta {
				db.Generator = unescapeXMLBytesToString(rawText, false)
			}
		case "DatabaseName":
			if topCtx() == ctxMeta {
				db.Name = unescapeXMLBytesToString(rawText, false)
			}
		case "DatabaseDescription":
			if topCtx() == ctxMeta {
				db.Description = unescapeXMLBytesToString(rawText, false)
			}
		case "Binary":
			if len(stack) >= 2 && stack[len(stack)-2] == ctxMetaBinaries {
				raw, err := decodeBase64StripWSInto(nil, rawText)
				if err == nil {
					if curMetaBinComp {
						if decData, gErr := gzipDecompress(raw); gErr == nil {
							raw = decData
						}
					}
					if metaBins == nil {
						metaBins = make(map[int]Attachment)
					}
					metaBins[curMetaBinID] = Attachment{Data: raw}
				}
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Binaries", "Meta":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "Item":
			if topCtx() == ctxCustomItem && curCustomKey != "" {
				parent := ctxMeta
				if len(customDataParents) > 0 {
					parent = customDataParents[len(customDataParents)-1]
				}
				switch parent {
				case ctxEntry:
					if len(entryStack) > 0 {
						e := entryStack[len(entryStack)-1]
						if e.CustomData == nil {
							e.CustomData = make(map[string]string)
						}
						e.CustomData[curCustomKey] = curCustomVal
					}
				case ctxGroup:
					if len(groupStack) > 0 {
						g := groupStack[len(groupStack)-1]
						if g.CustomData == nil {
							g.CustomData = make(map[string]string)
						}
						g.CustomData[curCustomKey] = curCustomVal
					}
				case ctxMeta:
					db.CustomData[curCustomKey] = curCustomVal
				}
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case "CustomData":
			if len(customDataParents) > 0 {
				customDataParents = customDataParents[:len(customDataParents)-1]
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
		return nil
	}

	i := 0
	n := len(xmlData)
	for i < n {
		ltRel := bytes.IndexByte(xmlData[i:], '<')
		if ltRel < 0 {
			break
		}
		lt := i + ltRel
		if lt > i {
			if useScratch {
				textScratch = append(textScratch, xmlData[i:lt]...)
			} else if textStart < 0 {
				textStart = i
			}
		}

		if lt+1 >= n {
			return nil, false, nil
		}
		next := xmlData[lt+1]

		// Processing instruction <?...?>
		if next == '?' {
			endRel := bytes.Index(xmlData[lt+2:], []byte("?>"))
			if endRel < 0 {
				return nil, false, nil
			}
			i = lt + 2 + endRel + 2
			continue
		}

		// Comment <!--...--> or <![CDATA[...]]>
		if next == '!' {
			if bytes.HasPrefix(xmlData[lt:], []byte("<!--")) {
				if !useScratch && textStart >= 0 {
					useScratch = true
					textScratch = append(textScratch[:0], xmlData[textStart:lt]...)
				}
				endRel := bytes.Index(xmlData[lt+4:], []byte("-->"))
				if endRel < 0 {
					return nil, false, nil
				}
				i = lt + 4 + endRel + 3
				continue
			}
			if bytes.HasPrefix(xmlData[lt:], []byte("<![CDATA[")) {
				if !useScratch {
					useScratch = true
					textScratch = textScratch[:0]
					if textStart >= 0 {
						textScratch = append(textScratch, xmlData[textStart:lt]...)
					}
				}
				endRel := bytes.Index(xmlData[lt+9:], []byte("]]>"))
				if endRel < 0 {
					return nil, false, nil
				}
				// Escape '<' and '&' from CDATA if unescapeXMLBytesToString runs, or append raw bytes directly
				// since CDATA carries literal unescaped characters! To keep unescapeXMLBytesToString exact when
				// mixing CDATA + entities, fall back to stdlib xml on CDATA (extremely rare in KDBX).
				return nil, false, nil
			}
			return nil, false, nil
		}

		// Closing tag </Name>
		if next == '/' {
			gtRel := bytes.IndexByte(xmlData[lt+2:], '>')
			if gtRel < 0 {
				return nil, false, nil
			}
			rawName := trimASCIIBytes(xmlData[lt+2 : lt+2+gtRel])
			name := localXMLName(rawName)
			var valSlice []byte
			if useScratch {
				valSlice = textScratch
			} else if textStart >= 0 {
				valSlice = xmlData[textStart:lt]
			}
			if err := onEndTag(name, valSlice); err != nil {
				return nil, false, err
			}
			textStart = -1
			useScratch = false
			textScratch = textScratch[:0]
			i = lt + 2 + gtRel + 1
			continue
		}

		// Opening or self-closing tag <Name attr="val" ...>
		j := lt + 1
		inQuote := byte(0)
		for j < n {
			c := xmlData[j]
			if inQuote != 0 {
				if c == inQuote {
					inQuote = 0
				}
			} else if c == '"' || c == '\'' {
				inQuote = c
			} else if c == '>' {
				break
			}
			j++
		}
		if j >= n {
			return nil, false, nil
		}
		tagBody := xmlData[lt+1 : j]
		selfClosing := false
		if len(tagBody) > 0 && tagBody[len(tagBody)-1] == '/' {
			selfClosing = true
			tagBody = tagBody[:len(tagBody)-1]
		}
		k := 0
		for k < len(tagBody) && tagBody[k] != ' ' && tagBody[k] != '\t' && tagBody[k] != '\r' && tagBody[k] != '\n' {
			k++
		}
		name := localXMLName(tagBody[:k])
		attrs := tagBody[k:]
		onStartTag(name, attrs)
		if selfClosing {
			if err := onEndTag(name, nil); err != nil {
				return nil, false, err
			}
		} else {
			textStart = j + 1
		}
		i = j + 1
	}

	if len(stack) != 0 {
		return nil, false, nil
	}
	if db.Root == nil {
		db.Root = NewGroup(db.Name)
	}
	return db, true, nil
}

func parseKDBXPayloadStdXML(xmlData []byte, innerStream *innerStreamCipher, innerBins []Attachment, header HeaderInfo) (*Database, error) {
	dec := xml.NewDecoder(bytes.NewReader(xmlData))
	db := &Database{
		Header:     header,
		CustomData: make(map[string]string),
	}
	metaBins := make(map[int]Attachment)

	type ctxKind int
	const (
		ctxNone ctxKind = iota
		ctxMeta
		ctxMetaBinaries
		ctxGroup
		ctxEntry
		ctxHistory
		ctxString
		ctxBinary
		ctxTimes
		ctxCustomData
		ctxCustomItem
	)

	var stack []ctxKind
	var customDataParents []ctxKind
	var groupStack []*Group
	var entryStack []*Entry
	var inHistory bool

	var curField StringField
	var curBinName string
	var curBinRef int
	var curBinHasRef bool
	var curMetaBinID int
	var curMetaBinComp bool
	var curCustomKey, curCustomVal string

	var curText strings.Builder
	var curValueProtected bool

	topCtx := func() ctxKind {
		if len(stack) == 0 {
			return ctxNone
		}
		return stack[len(stack)-1]
	}

	attrVal := func(attrs []xml.Attr, name string) (string, bool) {
		for _, a := range attrs {
			if strings.EqualFold(a.Name.Local, name) {
				return a.Value, true
			}
		}
		return "", false
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("keepass: parse XML payload: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			curText.Reset()
			if name == "Value" {
				p, _ := attrVal(t.Attr, "Protected")
				curValueProtected = isXMLTrue(p)
			}
			switch name {
			case "Meta":
				stack = append(stack, ctxMeta)
			case "Binaries":
				if topCtx() == ctxMeta {
					stack = append(stack, ctxMetaBinaries)
				} else {
					stack = append(stack, ctxNone)
				}
			case "Binary":
				if topCtx() == ctxMetaBinaries {
					idStr, _ := attrVal(t.Attr, "ID")
					curMetaBinID, _ = strconv.Atoi(strings.TrimSpace(idStr))
					compStr, _ := attrVal(t.Attr, "Compressed")
					curMetaBinComp = isXMLTrue(compStr)
					stack = append(stack, ctxBinary)
				} else if topCtx() == ctxEntry {
					curBinName = ""
					curBinRef = 0
					curBinHasRef = false
					stack = append(stack, ctxBinary)
				} else {
					stack = append(stack, ctxNone)
				}
			case "Group":
				g := &Group{IsExpanded: true}
				groupStack = append(groupStack, g)
				stack = append(stack, ctxGroup)
			case "Entry":
				e := &Entry{Fields: make(map[string]StringField, 6)}
				entryStack = append(entryStack, e)
				stack = append(stack, ctxEntry)
			case "History":
				inHistory = true
				stack = append(stack, ctxHistory)
			case "String":
				curField = StringField{}
				stack = append(stack, ctxString)
			case "Times":
				stack = append(stack, ctxTimes)
			case "CustomData":
				customDataParents = append(customDataParents, topCtx())
				stack = append(stack, ctxCustomData)
			case "Item":
				if topCtx() == ctxCustomData {
					curCustomKey, curCustomVal = "", ""
					stack = append(stack, ctxCustomItem)
				} else {
					stack = append(stack, ctxNone)
				}
			case "Value":
				if topCtx() == ctxBinary {
					if refStr, ok := attrVal(t.Attr, "Ref"); ok {
						if ref, err := strconv.Atoi(strings.TrimSpace(refStr)); err == nil {
							curBinRef = ref
							curBinHasRef = true
						}
					}
				}
			}

		case xml.CharData:
			curText.Write(t)

		case xml.EndElement:
			name := t.Name.Local
			text := curText.String()
			curText.Reset()

			if name == "Value" {
				val := text
				if curValueProtected {
					cleanB64 := stripWhitespace(text)
					raw, err := base64.StdEncoding.DecodeString(cleanB64)
					if err != nil {
						return nil, fmt.Errorf("keepass: decode protected Value Base64: %w", err)
					}
					innerStream.XOR(raw)
					val = string(raw)
				}
				switch topCtx() {
				case ctxString:
					curField.Value = val
					curField.Protected = curValueProtected
				case ctxCustomItem:
					curCustomVal = val
				case ctxBinary:
					if curBinHasRef && len(entryStack) > 0 {
						e := entryStack[len(entryStack)-1]
						var att Attachment
						att.Name = curBinName
						if curBinRef >= 0 && curBinRef < len(innerBins) {
							att.Data = append([]byte(nil), innerBins[curBinRef].Data...)
							att.Protected = innerBins[curBinRef].Protected
						} else if mb, ok := metaBins[curBinRef]; ok {
							att.Data = append([]byte(nil), mb.Data...)
							att.Protected = mb.Protected
						}
						e.Attachments = append(e.Attachments, att)
					}
				}
				curValueProtected = false
				continue
			}

			switch name {
			case "Generator":
				if topCtx() == ctxMeta {
					db.Generator = text
				}
			case "DatabaseName":
				if topCtx() == ctxMeta {
					db.Name = text
				}
			case "DatabaseDescription":
				if topCtx() == ctxMeta {
					db.Description = text
				}
			case "Key":
				switch topCtx() {
				case ctxString:
					curField.Key = text
				case ctxBinary:
					curBinName = text
				case ctxCustomItem:
					curCustomKey = text
				}
			case "String":
				if len(entryStack) > 0 && curField.Key != "" {
					e := entryStack[len(entryStack)-1]
					e.SetField(curField.Key, curField.Value, curField.Protected)
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Binary":
				if len(stack) >= 2 && stack[len(stack)-2] == ctxMetaBinaries {
					raw, err := base64.StdEncoding.DecodeString(stripWhitespace(text))
					if err == nil {
						if curMetaBinComp {
							if decData, gErr := gzipDecompress(raw); gErr == nil {
								raw = decData
							}
						}
						metaBins[curMetaBinID] = Attachment{Data: raw}
					}
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Binaries":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "UUID":
				if u, err := ParseUUIDBase64(stripWhitespace(text)); err == nil {
					if topCtx() == ctxEntry && len(entryStack) > 0 {
						entryStack[len(entryStack)-1].UUID = u
					} else if topCtx() == ctxGroup && len(groupStack) > 0 {
						groupStack[len(groupStack)-1].UUID = u
					}
				}
			case "Name":
				if topCtx() == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].Name = text
				}
			case "Notes":
				if topCtx() == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].Notes = text
				}
			case "IconID":
				if id, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
					if topCtx() == ctxEntry && len(entryStack) > 0 {
						entryStack[len(entryStack)-1].IconID = id
					} else if topCtx() == ctxGroup && len(groupStack) > 0 {
						groupStack[len(groupStack)-1].IconID = id
					}
				}
			case "Tags":
				if topCtx() == ctxEntry && len(entryStack) > 0 && strings.TrimSpace(text) != "" {
					parts := strings.FieldsFunc(text, func(r rune) bool {
						return r == ';' || r == ','
					})
					var tags []string
					for _, p := range parts {
						if tp := strings.TrimSpace(p); tp != "" {
							tags = append(tags, tp)
						}
					}
					entryStack[len(entryStack)-1].Tags = tags
				}
			case "CreationTime":
				if topCtx() == ctxTimes {
					tm := parseKDBXTime(text)
					if len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
						entryStack[len(entryStack)-1].CreatedAt = tm
					} else if len(stack) >= 2 && stack[len(stack)-2] == ctxGroup && len(groupStack) > 0 {
						groupStack[len(groupStack)-1].CreatedAt = tm
					}
				}
			case "LastModificationTime":
				if topCtx() == ctxTimes {
					tm := parseKDBXTime(text)
					if len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
						entryStack[len(entryStack)-1].UpdatedAt = tm
					} else if len(stack) >= 2 && stack[len(stack)-2] == ctxGroup && len(groupStack) > 0 {
						groupStack[len(groupStack)-1].UpdatedAt = tm
					}
				}
			case "LastAccessTime":
				if topCtx() == ctxTimes && len(stack) >= 2 && stack[len(stack)-2] == ctxEntry && len(entryStack) > 0 {
					entryStack[len(entryStack)-1].LastAccessed = parseKDBXTime(text)
				}
			case "IsExpanded":
				if topCtx() == ctxGroup && len(groupStack) > 0 {
					groupStack[len(groupStack)-1].IsExpanded = isXMLTrue(text)
				}
			case "Times":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "History":
				inHistory = false
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Entry":
				if len(entryStack) > 0 {
					finished := entryStack[len(entryStack)-1]
					entryStack = entryStack[:len(entryStack)-1]
					if inHistory && len(entryStack) > 0 {
						entryStack[len(entryStack)-1].History = append(entryStack[len(entryStack)-1].History, *finished)
					} else if len(groupStack) > 0 {
						groupStack[len(groupStack)-1].Entries = append(groupStack[len(groupStack)-1].Entries, finished)
					}
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Group":
				if len(groupStack) > 0 {
					finished := groupStack[len(groupStack)-1]
					groupStack = groupStack[:len(groupStack)-1]
					if len(groupStack) > 0 {
						groupStack[len(groupStack)-1].Groups = append(groupStack[len(groupStack)-1].Groups, finished)
					} else {
						db.Root = finished
					}
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Item":
				if topCtx() == ctxCustomItem && curCustomKey != "" {
					parent := ctxMeta
					if len(customDataParents) > 0 {
						parent = customDataParents[len(customDataParents)-1]
					}
					switch parent {
					case ctxEntry:
						if len(entryStack) > 0 {
							e := entryStack[len(entryStack)-1]
							if e.CustomData == nil {
								e.CustomData = make(map[string]string)
							}
							e.CustomData[curCustomKey] = curCustomVal
						}
					case ctxGroup:
						if len(groupStack) > 0 {
							g := groupStack[len(groupStack)-1]
							if g.CustomData == nil {
								g.CustomData = make(map[string]string)
							}
							g.CustomData[curCustomKey] = curCustomVal
						}
					case ctxMeta:
						db.CustomData[curCustomKey] = curCustomVal
					}
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "CustomData":
				if len(customDataParents) > 0 {
					customDataParents = customDataParents[:len(customDataParents)-1]
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case "Meta":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			}
		}
	}

	if db.Root == nil {
		db.Root = NewGroup(db.Name)
	}
	return db, nil
}

var xmlIndents = [...]string{
	"",
	"\t",
	"\t\t",
	"\t\t\t",
	"\t\t\t\t",
	"\t\t\t\t\t",
	"\t\t\t\t\t\t",
	"\t\t\t\t\t\t\t",
	"\t\t\t\t\t\t\t\t",
}

func indentTabs(depth int) string {
	if depth >= 0 && depth < len(xmlIndents) {
		return xmlIndents[depth]
	}
	return strings.Repeat("\t", max(0, depth))
}

func estimateGroupEntries(g *Group) int {
	if g == nil {
		return 0
	}
	n := len(g.Entries)
	for _, sub := range g.Groups {
		n += estimateGroupEntries(sub)
	}
	return n
}

func writeCustomDataXMLDepth(buf *bytes.Buffer, depth int, cd map[string]string) {
	if len(cd) == 0 {
		return
	}
	ind0 := indentTabs(depth)
	ind1 := indentTabs(depth + 1)
	ind2 := indentTabs(depth + 2)
	buf.WriteString(ind0)
	buf.WriteString("<CustomData>\n")
	keys := make([]string, 0, len(cd))
	for k := range cd {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		buf.WriteString(ind1)
		buf.WriteString("<Item>\n")
		writeTag(buf, ind2, "Key", k)
		writeTag(buf, ind2, "Value", cd[k])
		buf.WriteString(ind1)
		buf.WriteString("</Item>\n")
	}
	buf.WriteString(ind0)
	buf.WriteString("</CustomData>\n")
}

// buildKDBX4XML serializes db into a UTF-8 KDBX 4 XML payload, collecting binary attachments
// for the inner header and XORing every <Value Protected="True"> strictly in document order.
func buildKDBX4XML(db *Database, innerStream *innerStreamCipher) ([]byte, []Attachment, error) {
	var buf bytes.Buffer
	estEntries := estimateGroupEntries(db.Root)
	buf.Grow(max(4096, 1024+estEntries*640))

	buf.WriteString(`<?xml version="1.0" encoding="utf-8" standalone="yes"?>` + "\n<KeePassFile>\n")

	gen := db.Generator
	if gen == "" {
		gen = "myL4uncher"
	}
	name := db.Name
	if name == "" {
		name = "myL4uncher"
	}

	buf.WriteString("\t<Meta>\n")
	writeTag(&buf, "\t\t", "Generator", gen)
	writeTag(&buf, "\t\t", "DatabaseName", name)
	writeTag(&buf, "\t\t", "DatabaseDescription", db.Description)
	writeCustomDataXMLDepth(&buf, 2, db.CustomData)
	buf.WriteString("\t</Meta>\n")

	var bins []Attachment
	var scratch xmlWriteScratch
	root := db.Root
	if root == nil {
		root = NewGroup(name)
	}
	buf.WriteString("\t<Root>\n")
	if err := writeGroupXMLDepth(&buf, 2, root, innerStream, &bins, &scratch); err != nil {
		return nil, nil, err
	}
	buf.WriteString("\t</Root>\n</KeePassFile>\n")

	return buf.Bytes(), bins, nil
}

type xmlWriteScratch struct {
	raw []byte
	b64 []byte
	num [24]byte
}

func writeUUIDTag(buf *bytes.Buffer, indent string, u UUID) {
	buf.WriteString(indent)
	buf.WriteString("<UUID>")
	var enc [24]byte
	base64.StdEncoding.Encode(enc[:], u[:])
	buf.Write(enc[:])
	buf.WriteString("</UUID>\n")
}

func writeIntTag(buf *bytes.Buffer, indent, tag string, val int, scratch *xmlWriteScratch) {
	buf.WriteString(indent)
	buf.WriteByte('<')
	buf.WriteString(tag)
	buf.WriteByte('>')
	nb := strconv.AppendInt(scratch.num[:0], int64(val), 10)
	buf.Write(nb)
	buf.WriteString("</")
	buf.WriteString(tag)
	buf.WriteString(">\n")
}

func writeTimeTagV4(buf *bytes.Buffer, indent, tag string, t time.Time, scratch *xmlWriteScratch) {
	buf.WriteString(indent)
	buf.WriteByte('<')
	buf.WriteString(tag)
	buf.WriteByte('>')
	tb := appendKDBX4TimeBase64(scratch.num[:0], t)
	buf.Write(tb)
	buf.WriteString("</")
	buf.WriteString(tag)
	buf.WriteString(">\n")
}

func writeGroupXMLDepth(buf *bytes.Buffer, depth int, g *Group, innerStream *innerStreamCipher, bins *[]Attachment, scratch *xmlWriteScratch) error {
	if g.UUID.IsZero() {
		g.UUID = NewUUID()
	}
	ind0 := indentTabs(depth)
	ind1 := indentTabs(depth + 1)
	ind2 := indentTabs(depth + 2)

	buf.WriteString(ind0)
	buf.WriteString("<Group>\n")
	writeUUIDTag(buf, ind1, g.UUID)
	writeTag(buf, ind1, "Name", g.Name)
	writeTag(buf, ind1, "Notes", g.Notes)
	writeIntTag(buf, ind1, "IconID", g.IconID, scratch)
	buf.WriteString(ind1)
	buf.WriteString("<Times>\n")
	writeTimeTagV4(buf, ind2, "CreationTime", g.CreatedAt, scratch)
	writeTimeTagV4(buf, ind2, "LastModificationTime", g.UpdatedAt, scratch)
	writeTimeTagV4(buf, ind2, "LastAccessTime", time.Now().UTC(), scratch)
	buf.WriteString(ind2)
	buf.WriteString("<Expires>False</Expires>\n")
	buf.WriteString(ind1)
	buf.WriteString("</Times>\n")
	buf.WriteString(ind1)
	if g.IsExpanded {
		buf.WriteString("<IsExpanded>True</IsExpanded>\n")
	} else {
		buf.WriteString("<IsExpanded>False</IsExpanded>\n")
	}
	writeCustomDataXMLDepth(buf, depth+1, g.CustomData)

	for _, e := range g.Entries {
		if err := writeEntryXMLDepth(buf, depth+1, e, innerStream, bins, true, scratch); err != nil {
			return err
		}
	}
	for _, sub := range g.Groups {
		if err := writeGroupXMLDepth(buf, depth+1, sub, innerStream, bins, scratch); err != nil {
			return err
		}
	}
	buf.WriteString(ind0)
	buf.WriteString("</Group>\n")
	return nil
}

func containsStrSlice(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func writeEntryXMLDepth(buf *bytes.Buffer, depth int, e *Entry, innerStream *innerStreamCipher, bins *[]Attachment, includeHistory bool, scratch *xmlWriteScratch) error {
	if e.UUID.IsZero() {
		e.UUID = NewUUID()
	}
	ind0 := indentTabs(depth)
	ind1 := indentTabs(depth + 1)
	ind2 := indentTabs(depth + 2)

	buf.WriteString(ind0)
	buf.WriteString("<Entry>\n")
	writeUUIDTag(buf, ind1, e.UUID)
	writeIntTag(buf, ind1, "IconID", e.IconID, scratch)
	if len(e.Tags) == 0 {
		buf.WriteString(ind1)
		buf.WriteString("<Tags></Tags>\n")
	} else {
		writeTag(buf, ind1, "Tags", strings.Join(e.Tags, ";"))
	}
	buf.WriteString(ind1)
	buf.WriteString("<Times>\n")
	writeTimeTagV4(buf, ind2, "CreationTime", e.CreatedAt, scratch)
	writeTimeTagV4(buf, ind2, "LastModificationTime", e.UpdatedAt, scratch)
	writeTimeTagV4(buf, ind2, "LastAccessTime", e.LastAccessed, scratch)
	buf.WriteString(ind2)
	buf.WriteString("<Expires>False</Expires>\n")
	buf.WriteString(ind1)
	buf.WriteString("</Times>\n")
	writeCustomDataXMLDepth(buf, depth+1, e.CustomData)

	var orderBuf [12]string
	order := orderBuf[:0]
	for _, k := range e.FieldOrder {
		if _, ok := e.Fields[k]; ok && !containsStrSlice(order, k) {
			order = append(order, k)
		}
	}
	if len(order) < len(e.Fields) {
		var restBuf [12]string
		rest := restBuf[:0]
		for k := range e.Fields {
			if !containsStrSlice(order, k) {
				rest = append(rest, k)
			}
		}
		sort.Strings(rest)
		order = append(order, rest...)
	}

	for _, k := range order {
		sf := e.Fields[k]
		buf.WriteString(ind1)
		buf.WriteString("<String>\n")
		writeTag(buf, ind2, "Key", sf.Key)
		if sf.Protected {
			vLen := len(sf.Value)
			if cap(scratch.raw) < vLen {
				scratch.raw = make([]byte, vLen)
			} else {
				scratch.raw = scratch.raw[:vLen]
			}
			copy(scratch.raw, sf.Value)
			innerStream.XOR(scratch.raw)

			encLen := base64.StdEncoding.EncodedLen(vLen)
			if cap(scratch.b64) < encLen {
				scratch.b64 = make([]byte, encLen)
			} else {
				scratch.b64 = scratch.b64[:encLen]
			}
			base64.StdEncoding.Encode(scratch.b64, scratch.raw)

			buf.WriteString(ind2)
			buf.WriteString(`<Value Protected="True">`)
			buf.Write(scratch.b64)
			buf.WriteString("</Value>\n")
		} else {
			writeTag(buf, ind2, "Value", sf.Value)
		}
		buf.WriteString(ind1)
		buf.WriteString("</String>\n")
	}

	for _, att := range e.Attachments {
		refIdx := len(*bins)
		*bins = append(*bins, Attachment{
			Name:      att.Name,
			Data:      append([]byte(nil), att.Data...),
			Protected: att.Protected,
		})
		buf.WriteString(ind1)
		buf.WriteString("<Binary>\n")
		writeTag(buf, ind2, "Key", att.Name)
		buf.WriteString(ind2)
		buf.WriteString(`<Value Ref="`)
		buf.Write(strconv.AppendInt(scratch.num[:0], int64(refIdx), 10))
		buf.WriteString("\" />\n")
		buf.WriteString(ind1)
		buf.WriteString("</Binary>\n")
	}

	if includeHistory && len(e.History) > 0 {
		buf.WriteString(ind1)
		buf.WriteString("<History>\n")
		for i := range e.History {
			hist := e.History[i]
			if err := writeEntryXMLDepth(buf, depth+2, &hist, innerStream, bins, false, scratch); err != nil {
				return err
			}
		}
		buf.WriteString(ind1)
		buf.WriteString("</History>\n")
	}

	buf.WriteString(ind0)
	buf.WriteString("</Entry>\n")
	return nil
}

func needsXMLEscape(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<', '>', '&', '"', '\'', '\t', '\n', '\r':
			return true
		}
	}
	return false
}

func writeTag(buf *bytes.Buffer, indent, tag, val string) {
	buf.WriteString(indent)
	buf.WriteByte('<')
	buf.WriteString(tag)
	buf.WriteByte('>')
	if !needsXMLEscape(val) {
		buf.WriteString(val)
	} else {
		_ = xml.EscapeText(buf, []byte(val))
	}
	buf.WriteString("</")
	buf.WriteString(tag)
	buf.WriteString(">\n")
}

func gzipDecompress(data []byte) ([]byte, error) {
	const maxDecompressedBytes = 256 << 20 // 256 MiB decompression bomb guard
	var r *gzip.Reader
	var err error
	if pooled := gzipReaderPool.Get(); pooled != nil {
		r = pooled.(*gzip.Reader)
		err = r.Reset(bytes.NewReader(data))
	} else {
		r, err = gzip.NewReader(bytes.NewReader(data))
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = r.Close()
		gzipReaderPool.Put(r)
	}()

	var out bytes.Buffer
	out.Grow(min(maxDecompressedBytes, max(4096, len(data)*4)))
	written, err := io.Copy(&out, io.LimitReader(r, maxDecompressedBytes+1))
	if err != nil {
		return nil, err
	}
	if written > maxDecompressedBytes {
		return nil, fmt.Errorf("keepass: decompressed gzip payload exceeds %d MiB limit", maxDecompressedBytes>>20)
	}
	return out.Bytes(), nil
}

func gzipCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(max(512, len(data)/2))
	w := gzipWriterPool.Get().(*gzip.Writer)
	w.Reset(&buf)
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		w.Reset(io.Discard)
		gzipWriterPool.Put(w)
		return nil, err
	}
	err := w.Close()
	w.Reset(io.Discard)
	gzipWriterPool.Put(w)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
