package ui

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/e14tech/ionchat/internal/proto"
)

const (
	colorMe   = "#1a5fb4"
	colorThem = "#c64600"
)

// transcriptMessageHTML renders one chat line as rich text. User content is
// HTML-escaped without altering Unicode or emoji code points.
func transcriptMessageHTML(ts, who, text, myCall string) string {
	color := colorThem
	if myCall != "" && strings.EqualFold(who, myCall) {
		color = colorMe
	}
	body := html.EscapeString(proto.SanitizeUTF8(text))
	body = strings.ReplaceAll(body, "\n", "<br>")
	return fmt.Sprintf(
		"<p style='margin:6px 0;'><b style='color:%s'>%s</b> "+
			"<span style='color:#888; font-size:11px;'>%s</span><br>%s</p>",
		color,
		html.EscapeString(proto.SanitizeUTF8(who)),
		html.EscapeString(proto.SanitizeUTF8(ts)),
		body)
}

// transcriptSystemHTML renders a system or RF event line.
func transcriptSystemHTML(text string) string {
	return "<p style='color:#777; margin:4px 0;'><i>" + html.EscapeString(proto.SanitizeUTF8(text)) + "</i></p>"
}

// transcriptAttachmentHTML renders an incoming file card. The filename may
// contain Unicode; the transfer id is hex and is safe in an href.
func transcriptAttachmentHTML(name, size, fileID string) string {
	return fmt.Sprintf(
		"<div style='border:1px solid #bbb; padding:6px; margin:4px 0;'><b>Attachment:</b> %s (%s)<br>"+
			"<a href='open:%s'>Open</a> &nbsp; <a href='save:%s'>Save</a></div>",
		html.EscapeString(proto.SanitizeUTF8(name)),
		html.EscapeString(size),
		html.EscapeString(fileID),
		html.EscapeString(fileID))
}

// composeText returns the chat input as valid UTF-8, preserving emoji and
// other non-ASCII runes. Leading and trailing Unicode space is trimmed.
func composeText(text string) string {
	return strings.TrimSpace(proto.SanitizeUTF8(text))
}

// fileURL builds a file:// URL that keeps UTF-8 path segments intact.
func fileURL(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	return u.String()
}
