package registrymirror

import "regexp"

// malformedShortcodeOpen matches a Hugo shortcode opening delimiter that has
// stray whitespace between the braces and the directive marker, e.g. "{{ <",
// "{{  %", or a non-breaking space "{{ <".
//
// Hugo requires the marker ("<" for HTML/block shortcodes, "%" for markdown
// shortcodes) to immediately follow "{{" with no intervening whitespace. A
// space there makes Hugo stop recognizing the opening tag while still
// recognizing the paired closing tag, which aborts the entire site build with:
//
//	shortcode "X" does not evaluate .Inner or .InnerDeindent, yet a closing tag was provided
//
// Provider docs mirrored from registry.opentofu.org occasionally emit this
// malformed form. Because a single bad page fails the whole downstream Hugo
// build in pulumi/registry, we repair the delimiter before uploading the docs
// to the mirror, so every consumer receives well-formed content.
//
// The pattern is intentionally narrow: it only collapses horizontal whitespace
// (space, tab, and Unicode space separators such as U+00A0) that sits between
// "{{" and a following "<" or "%". A space after "{{" followed by anything else
// (e.g. a Go template expression "{{ .Value }}") is left untouched, and the
// closing side (e.g. the legitimate space in `... yaml" >}}`) is never
// modified. \p{Zs} deliberately excludes newlines, so the match never spans
// lines.
var malformedShortcodeOpen = regexp.MustCompile(`\{\{[\t\p{Zs}]+([<%])`)

// sanitizeShortcodeDelimiters repairs malformed Hugo shortcode opening
// delimiters of the form "{{ <" / "{{ %" back to the well-formed "{{<" / "{{%".
//
// It returns the repaired content and the number of delimiters repaired. When
// the content is already well-formed the count is 0 and the input is returned
// unchanged.
func sanitizeShortcodeDelimiters(content string) (string, int) {
	n := len(malformedShortcodeOpen.FindAllStringIndex(content, -1))
	if n == 0 {
		return content, 0
	}
	return malformedShortcodeOpen.ReplaceAllString(content, "{{$1"), n
}
