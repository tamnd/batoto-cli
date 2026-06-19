package batoto

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// ParseSearch parses the HTML from the bato.to search or browse page and
// returns a slice of Series records, one per series card found.
func ParseSearch(body []byte) ([]Series, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("parse html: %w", err)
	}
	var results []Series
	seen := map[string]bool{}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			href := attr(n, "href")
			if strings.HasPrefix(href, "/title/") || strings.HasPrefix(href, "/series/") {
				id, slug := parseSeriesHref(href)
				if id != "" && !seen[id] {
					seen[id] = true
					s := extractSeriesCard(n, id, slug)
					if s.Title != "" {
						results = append(results, s)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return results, nil
}

// ParseSeriesDetail parses the HTML from a bato.to series detail page and
// returns a populated Series record.
func ParseSeriesDetail(body []byte) (Series, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Series{}, fmt.Errorf("parse html: %w", err)
	}
	s := Series{}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			cls := attr(n, "class")
			switch {
			case n.Data == "h3" && containsClass(cls, "item-title"):
				s.Title = strings.TrimSpace(textContent(n))
			case n.Data == "title":
				// Fallback: extract title from <title> tag.
				t := strings.TrimSpace(textContent(n))
				t = strings.TrimSuffix(t, " | Bato.to")
				t = strings.TrimSuffix(t, " - Bato.To")
				if s.Title == "" && t != "" {
					s.Title = t
				}
			case n.Data == "div" && containsClass(cls, "attr-item"):
				parseAttrItem(n, &s)
			case n.Data == "div" && containsClass(cls, "item-summary"):
				if s.Desc == "" {
					s.Desc = strings.TrimSpace(textContent(n))
				}
			case n.Data == "meta":
				if attr(n, "property") == "og:image" {
					s.Cover = attr(n, "content")
				}
			}
		}
		// Walk the series ID from the canonical URL meta tag.
		if n.Type == html.ElementNode && n.Data == "link" && attr(n, "rel") == "canonical" {
			href := attr(n, "href")
			id, slug := parseSeriesHref(href)
			if id != "" && s.ID == "" {
				s.ID = id
				s.Slug = slug
				s.URL = href
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return s, nil
}

// ParseChapters parses the chapter list from a bato.to series page HTML.
// Returns the chapters and the series title found in the page.
func ParseChapters(body []byte) ([]Chapter, string, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("parse html: %w", err)
	}

	var seriesTitle string
	var chapters []Chapter
	seen := map[string]bool{}

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			cls := attr(n, "class")
			switch {
			case n.Data == "h3" && containsClass(cls, "item-title"):
				if seriesTitle == "" {
					seriesTitle = strings.TrimSpace(textContent(n))
				}
			case n.Data == "a" && strings.HasPrefix(attr(n, "href"), "/chapter/"):
				ch := extractChapter(n)
				if ch.ID != "" && !seen[ch.ID] {
					seen[ch.ID] = true
					chapters = append(chapters, ch)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	// If we found series title from title tag
	if seriesTitle == "" {
		var titleWalk func(*html.Node)
		titleWalk = func(n *html.Node) {
			if n.Type == html.ElementNode && n.Data == "title" {
				t := strings.TrimSpace(textContent(n))
				t = strings.TrimSuffix(t, " | Bato.to")
				t = strings.TrimSuffix(t, " - Bato.To")
				seriesTitle = t
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				titleWalk(c)
			}
		}
		titleWalk(doc)
	}

	return chapters, seriesTitle, nil
}

// --- helpers ---

var seriesHrefRE = regexp.MustCompile(`^(?:https?://[^/]+)?/(?:series|title)/([^/]+)(?:/([^/?#]*))?`)

// parseSeriesHref extracts the series ID and optional slug from a series href.
// Returns ("", "") if the href does not match.
func parseSeriesHref(href string) (id, slug string) {
	m := seriesHrefRE.FindStringSubmatch(href)
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// extractSeriesCard builds a Series record from the anchor element and its
// surrounding card structure.
func extractSeriesCard(a *html.Node, id, slug string) Series {
	s := Series{
		ID:   id,
		Slug: slug,
		URL:  BaseURL + "/series/" + id,
	}
	if slug != "" {
		s.URL = BaseURL + "/series/" + id + "/" + slug
	}

	// Try to get the title from the img alt or the anchor text.
	s.Title = strings.TrimSpace(anchorTitle(a))

	// Look at siblings and parents for genre / update info.
	parent := a.Parent
	if parent != nil {
		s.Title = fillFromCard(parent, &s)
	}

	return s
}

// anchorTitle extracts a title from an anchor element: first tries img[alt],
// then falls back to the text content of the anchor.
func anchorTitle(a *html.Node) string {
	for c := a.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "img" {
			if alt := attr(c, "alt"); alt != "" {
				return alt
			}
		}
	}
	return textContent(a)
}

// fillFromCard walks the card's parent to collect genres and other metadata.
// Returns the best title found.
func fillFromCard(card *html.Node, s *Series) string {
	title := s.Title
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			cls := attr(n, "class")
			switch {
			case containsClass(cls, "item-title"):
				t := strings.TrimSpace(textContent(n))
				if t != "" {
					title = t
				}
			case containsClass(cls, "item-genre") || n.Data == "genre":
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if g := strings.TrimSpace(textContent(c)); g != "" {
						s.Genres = appendUniq(s.Genres, strings.ToLower(g))
					}
				}
			case containsClass(cls, "item-update") || containsClass(cls, "update-date"):
				if t := strings.TrimSpace(textContent(n)); t != "" && s.LastUpdate == "" {
					s.LastUpdate = t
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(card)
	return title
}

// parseAttrItem parses an attribute row on the series detail page.
// The format is: <div class="attr-item"><span>Label:</span> <span>value</span></div>
func parseAttrItem(n *html.Node, s *Series) {
	spans := childrenByTag(n, "span")
	if len(spans) < 2 {
		return
	}
	label := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(textContent(spans[0])), ":"))
	value := strings.TrimSpace(textContent(spans[1]))
	links := childrenByTag(spans[1], "a")
	switch label {
	case "author", "authors":
		for _, a := range links {
			if t := strings.TrimSpace(textContent(a)); t != "" {
				s.Authors = appendUniq(s.Authors, t)
			}
		}
		if len(s.Authors) == 0 && value != "" {
			s.Authors = splitComma(value)
		}
	case "artist", "artists":
		for _, a := range links {
			if t := strings.TrimSpace(textContent(a)); t != "" {
				s.Artists = appendUniq(s.Artists, t)
			}
		}
		if len(s.Artists) == 0 && value != "" {
			s.Artists = splitComma(value)
		}
	case "genres", "genre", "tags", "tag":
		for _, a := range links {
			if g := strings.TrimSpace(textContent(a)); g != "" {
				s.Genres = appendUniq(s.Genres, strings.ToLower(g))
			}
		}
	case "status":
		s.Status = strings.ToLower(value)
	case "original language", "original lang", "origin":
		s.OrigLang = strings.ToLower(value)
	case "rating":
		s.Rating = value
	}
}

// extractChapter builds a Chapter from a chapter link anchor element and its
// surrounding context (sibling nodes for date, group, etc.).
func extractChapter(a *html.Node) Chapter {
	href := attr(a, "href")
	id := strings.TrimPrefix(href, "/chapter/")
	if idx := strings.Index(id, "/"); idx != -1 {
		id = id[:idx]
	}
	if idx := strings.Index(id, "?"); idx != -1 {
		id = id[:idx]
	}
	ch := Chapter{
		ID:  id,
		URL: BaseURL + "/chapter/" + id,
	}

	// Parse chapter number and title from link text.
	text := strings.TrimSpace(textContent(a))
	ch.Number, ch.Title = parseChapterText(text)

	// Look at the parent for date and group info.
	if a.Parent != nil {
		fillChapterFromParent(a.Parent, &ch)
	}

	return ch
}

// parseChapterText splits "Chapter 1100 - The Knight of the Sea" into
// number="1100" and title="The Knight of the Sea".
func parseChapterText(text string) (number, title string) {
	text = strings.TrimSpace(text)
	// Common prefix patterns: "Chapter N", "Ch. N", "Vol. V Ch. N"
	chapRE := regexp.MustCompile(`(?i)(?:Vol\.\s*\d+\s*)?Ch(?:apter|\.)\s*(\S+)(?:\s*[-:]\s*(.+))?`)
	m := chapRE.FindStringSubmatch(text)
	if m != nil {
		number = m[1]
		title = strings.TrimSpace(m[2])
		return
	}
	// Fallback: use entire text as number.
	number = text
	return
}

// fillChapterFromParent walks sibling and parent nodes to find the chapter's
// upload date, scanlation group, and language.
func fillChapterFromParent(parent *html.Node, ch *Chapter) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			cls := attr(n, "class")
			switch {
			case n.Data == "time":
				if dt := attr(n, "datetime"); dt != "" && ch.UploadDate == "" {
					ch.UploadDate = dt
				} else if ch.UploadDate == "" {
					ch.UploadDate = strings.TrimSpace(textContent(n))
				}
			case containsClass(cls, "chapter-group") || containsClass(cls, "scan-group"):
				if ch.Group == "" {
					ch.Group = strings.TrimSpace(textContent(n))
				}
			case n.Data == "span" && containsClass(cls, "lang") || containsClass(cls, "lang-flag"):
				if ch.Lang == "" {
					ch.Lang = strings.TrimSpace(attr(n, "title"))
					if ch.Lang == "" {
						ch.Lang = strings.TrimSpace(textContent(n))
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(parent)
}

// attr returns the value of an HTML attribute, or "".
func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// containsClass reports whether the class attribute value includes cls.
func containsClass(classAttr, cls string) bool {
	for _, c := range strings.Fields(classAttr) {
		if c == cls {
			return true
		}
	}
	return false
}

// textContent returns the concatenated text content of a node and all descendants.
func textContent(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// childrenByTag returns all direct children with the given tag name.
func childrenByTag(n *html.Node, tag string) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == tag {
			out = append(out, c)
		}
	}
	return out
}

// appendUniq appends s to the slice only if it is not already present.
func appendUniq(ss []string, s string) []string {
	for _, e := range ss {
		if e == s {
			return ss
		}
	}
	return append(ss, s)
}

// splitComma splits a comma-separated string and trims whitespace.
func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
