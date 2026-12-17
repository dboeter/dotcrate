package ui

import (
	"net/http"

	"github.com/dboeter/dotcrate/internal/app"
)

// getSearch answers the facade's search. The query is text the user
// typed, so it travels plain, not as a ref. A page that gives up on the
// request ends the search with it.
func (s *Server) getSearch(r *http.Request) (any, error) {
	q := r.URL.Query()
	if !q.Has("q") {
		return nil, badRequest("missing query parameter q")
	}
	return s.call(nil, nil, func(revision int64) (any, error) {
		found, err := s.f.Search(r.Context(), q.Get("q"))
		if err != nil {
			return nil, err
		}
		return searchResponse(revision, found), nil
	})
}

func searchResponse(revision int64, v app.SearchView) SearchResponse {
	return SearchResponse{
		Revision:  revision,
		Query:     line(v.Query),
		Hits:      each(v.Hits, searchHitOf),
		Truncated: v.Truncated,
		Skipped: SearchSkipped{
			Binary: v.Skipped.Binary, Large: v.Skipped.Large, NonRegular: v.Skipped.NonRegular,
			Unreadable: v.Skipped.Unreadable, Outside: v.Skipped.Outside,
		},
	}
}

func searchHitOf(h app.SearchHit) SearchHit {
	return SearchHit{
		ID: line(h.ID), Type: line(string(h.Type)), Origin: line(h.Origin),
		Name: line(h.Name), Installed: line(h.Installed),
		Matches: each(h.Matches, searchMatchOf), More: h.More,
	}
}

func searchMatchOf(m app.SearchMatch) SearchMatch {
	out := SearchMatch{Field: line(string(m.Field)), File: line(m.File), Line: m.Line, Excerpt: line(m.Excerpt)}
	if m.Path != "" {
		ref := newRef(m.Path)
		out.Path = &ref
	}
	return out
}
