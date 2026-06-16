package batoto_test

import (
	"testing"

	"github.com/tamnd/batoto-cli/batoto"
)

// Minimal fixture HTML that mimics a bato.to search result page.
const searchFixture = `<!DOCTYPE html>
<html>
<body>
<div class="item-inner">
  <a href="/series/103573/one-piece">
    <img src="https://cdn.bato.to/cover/103573.webp" alt="One Piece" />
  </a>
  <div class="item-text">
    <a class="item-title" href="/series/103573/one-piece">One Piece</a>
    <div class="item-genre">
      <span>action</span><span>adventure</span>
    </div>
    <div class="item-update">Updated 2 hours ago</div>
  </div>
</div>
<div class="item-inner">
  <a href="/series/200001/naruto">
    <img src="https://cdn.bato.to/cover/200001.webp" alt="Naruto" />
  </a>
  <div class="item-text">
    <a class="item-title" href="/series/200001/naruto">Naruto</a>
    <div class="item-genre">
      <span>action</span><span>shonen</span>
    </div>
  </div>
</div>
</body>
</html>`

const detailFixture = `<!DOCTYPE html>
<html>
<head>
  <title>One Piece | Bato.to</title>
  <link rel="canonical" href="https://bato.to/series/103573/one-piece" />
  <meta property="og:image" content="https://cdn.bato.to/cover/103573.webp" />
</head>
<body>
<h3 class="item-title">One Piece</h3>
<div class="attr-item">
  <span>Author:</span>
  <span><a>Oda Eiichiro</a></span>
</div>
<div class="attr-item">
  <span>Genres:</span>
  <span><a>action</a><a>adventure</a><a>comedy</a></span>
</div>
<div class="attr-item">
  <span>Status:</span>
  <span>Ongoing</span>
</div>
<div class="attr-item">
  <span>Original Language:</span>
  <span>Japanese</span>
</div>
<div class="item-summary">
  <div>Gol D. Roger was known as the Pirate King...</div>
</div>
</body>
</html>`

const chaptersFixture = `<!DOCTYPE html>
<html>
<head><title>One Piece | Bato.to</title></head>
<body>
<h3 class="item-title">One Piece</h3>
<div class="chapter-list">
  <div class="chapter-item" id="chapter-2089734">
    <a href="/chapter/2089734">Chapter 1100 - The Knight of the Sea</a>
    <span class="chapter-group">Official</span>
    <time datetime="2024-01-15T12:00:00Z">Jan 15, 2024</time>
  </div>
  <div class="chapter-item" id="chapter-2089000">
    <a href="/chapter/2089000">Chapter 1099 - Flashback</a>
    <span class="chapter-group">Official</span>
    <time datetime="2024-01-08T12:00:00Z">Jan 8, 2024</time>
  </div>
</div>
</body>
</html>`

func TestParseSearchEmpty(t *testing.T) {
	results, err := batoto.ParseSearch([]byte("<html><body></body></html>"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestParseSearchCards(t *testing.T) {
	results, err := batoto.ParseSearch([]byte(searchFixture))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) < 1 {
		t.Fatalf("expected at least 1 result, got %d", len(results))
	}
	first := results[0]
	if first.ID == "" {
		t.Error("first result has empty ID")
	}
	if first.URL == "" {
		t.Error("first result has empty URL")
	}
}

func TestParseDetailTitle(t *testing.T) {
	s, err := batoto.ParseSeriesDetail([]byte(detailFixture))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Title == "" {
		t.Error("parsed title is empty")
	}
	if s.ID == "" {
		t.Error("parsed ID is empty")
	}
}

func TestParseDetailGenres(t *testing.T) {
	s, err := batoto.ParseSeriesDetail([]byte(detailFixture))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(s.Genres) == 0 {
		t.Error("expected genres to be parsed, got none")
	}
}

func TestParseDetailCover(t *testing.T) {
	s, err := batoto.ParseSeriesDetail([]byte(detailFixture))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Cover == "" {
		t.Error("expected cover to be parsed, got empty")
	}
}

func TestParseChaptersEmpty(t *testing.T) {
	chapters, _, err := batoto.ParseChapters([]byte("<html><body></body></html>"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(chapters) != 0 {
		t.Errorf("expected 0 chapters, got %d", len(chapters))
	}
}

func TestParseChaptersList(t *testing.T) {
	chapters, seriesTitle, err := batoto.ParseChapters([]byte(chaptersFixture))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(chapters) < 1 {
		t.Fatalf("expected at least 1 chapter, got %d", len(chapters))
	}
	first := chapters[0]
	if first.ID == "" {
		t.Error("first chapter has empty ID")
	}
	if first.URL == "" {
		t.Error("first chapter has empty URL")
	}
	_ = seriesTitle
}
