package batoto

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go registers the batoto kit Domain so a blank import in a
// multi-domain host enables the driver:
//
//	import _ "github.com/tamnd/batoto-cli/batoto"
func init() { kit.Register(Domain{}) }

// Domain is the bato.to driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme and the identity the single-site binary inherits.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme:  "batoto",
		Aliases: []string{"bato"},
		Hosts:   []string{Host},
		Identity: kit.Identity{
			Binary: "batoto",
			Short:  "Browse and search manga on bato.to",
			Long: `batoto is a command-line tool for bato.to, one of the largest public
manga scanlation communities.

It reads series listings, search results, and chapter lists over plain HTTPS
and prints clean records that pipe into your other tools. No API key needed.

Note: bato.to uses Cloudflare. Requests from datacenter IPs may be blocked
(exit 5). Run batoto from a residential network if you see that error.

Quick start:
  batoto search "one piece"
  batoto top --sort views
  batoto manga 103573
  batoto chapters 103573`,
			Site: Host,
			Repo: "https://github.com/tamnd/batoto-cli",
		},
	}
}

// Register installs the client factory and the four batoto operations onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "search",
		Group:   "browse",
		Summary: "Search for manga by keyword",
		Args:    []kit.Arg{{Name: "query", Help: "search keyword"}},
	}, searchOp)

	kit.Handle(app, kit.OpMeta{
		Name:    "top",
		Group:   "browse",
		Summary: "List top manga by views or recent update",
	}, topOp)

	kit.Handle(app, kit.OpMeta{
		Name:     "manga",
		Group:    "read",
		Single:   true,
		Resolver: true,
		URIType:  "series",
		Summary:  "Fetch details for one manga series",
		Args:     []kit.Arg{{Name: "id", Help: "series ID or URL"}},
	}, mangaOp)

	kit.Handle(app, kit.OpMeta{
		Name:    "chapters",
		Group:   "read",
		Summary: "List chapters for a manga series",
		Args:    []kit.Arg{{Name: "manga-id", Help: "series ID or URL"}},
	}, chaptersOp)
}

// newClient builds a Client from the kit Config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := DefaultConfig()
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.Timeout = cfg.Timeout
	}
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	return NewClient(c), nil
}

// --- input structs ---

type searchInput struct {
	Query  string  `kit:"arg"          help:"search keyword"`
	Lang   string  `kit:"flag"         help:"language filter (en, zh, ko, ja, ...)" default:"en"`
	Limit  int     `kit:"flag,inherit" help:"max results"                           default:"20"`
	Client *Client `kit:"inject"`
}

type topInput struct {
	Sort   string  `kit:"flag"         help:"sort: views|update|create|rating|title_az" default:"views"`
	Genre  string  `kit:"flag"         help:"genre slug (action, romance, fantasy, ...)"`
	Lang   string  `kit:"flag"         help:"language filter (en, zh, ko, ja, ...)"      default:"en"`
	Limit  int     `kit:"flag,inherit" help:"max results"                                default:"30"`
	Client *Client `kit:"inject"`
}

type mangaInput struct {
	ID     string  `kit:"arg"   help:"series ID or URL"`
	Client *Client `kit:"inject"`
}

type chaptersInput struct {
	ID     string  `kit:"arg"          help:"series ID or URL"`
	Lang   string  `kit:"flag"         help:"language filter (en, zh, ko, ...)"`
	Limit  int     `kit:"flag,inherit" help:"max chapters"  default:"100"`
	Asc    bool    `kit:"flag"         help:"ascending chapter order (oldest first)"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func searchOp(ctx context.Context, in searchInput, emit func(Series) error) error {
	results, err := in.Client.Search(ctx, in.Query, in.Lang, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	if len(results) == 0 {
		return errs.NotFound("no results for %q", in.Query)
	}
	for _, s := range results {
		if err := emit(s); err != nil {
			return err
		}
	}
	return nil
}

func topOp(ctx context.Context, in topInput, emit func(Series) error) error {
	results, err := in.Client.Top(ctx, in.Sort, in.Genre, in.Lang, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	if len(results) == 0 {
		return errs.NotFound("no results")
	}
	for _, s := range results {
		if err := emit(s); err != nil {
			return err
		}
	}
	return nil
}

func mangaOp(ctx context.Context, in mangaInput, emit func(*Series) error) error {
	s, err := in.Client.GetSeries(ctx, in.ID)
	if err != nil {
		return mapErr(err)
	}
	return emit(s)
}

func chaptersOp(ctx context.Context, in chaptersInput, emit func(Chapter) error) error {
	chapters, err := in.Client.GetChapters(ctx, in.ID, in.Lang, in.Asc, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	if len(chapters) == 0 {
		return errs.NotFound("no chapters for %q", in.ID)
	}
	for _, ch := range chapters {
		if err := emit(ch); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver ---

// Classify turns a series ID or bato.to URL into the canonical (uriType, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("batoto: empty input")
	}
	// Full URL.
	if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && (parts[0] == "series" || parts[0] == "title") {
			return "series", parts[1], nil
		}
		if len(parts) >= 2 && parts[0] == "chapter" {
			return "chapter", parts[1], nil
		}
		return "", "", errs.Usage("batoto: unrecognized bato.to URL: %q", input)
	}
	// Bare numeric ID (series).
	isNum := true
	for _, r := range input {
		if r < '0' || r > '9' {
			isNum = false
			break
		}
	}
	if isNum {
		return "series", input, nil
	}
	return "", "", errs.Usage("batoto: unrecognized reference: %q (pass a series ID or URL)", input)
}

// Locate returns the canonical bato.to URL for a (uriType, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "series":
		return BaseURL + "/series/" + id, nil
	case "chapter":
		return BaseURL + "/chapter/" + id, nil
	default:
		return "", errs.Usage("batoto has no resource type %q", uriType)
	}
}

// mapErr converts library errors into kit error kinds with appropriate exit codes.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return errs.NotFound("%s", err.Error())
	}
	if errors.Is(err, ErrBlocked) {
		// KindRateLimited maps to exit 5, which is the conventional "blocked"
		// exit code for the tamnd/*-cli family.
		return errs.RateLimited("%s", err.Error())
	}
	return err
}

