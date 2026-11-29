package tmdb

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// Show is a TV show's details.
type Show struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	OriginalName   string  `json:"original_name"`
	Overview       string  `json:"overview"`
	Tagline        string  `json:"tagline"`
	FirstAirDate   string  `json:"first_air_date"`
	EpisodeRunTime []int   `json:"episode_run_time"`
	PosterPath     string  `json:"poster_path"`
	BackdropPath   string  `json:"backdrop_path"`
	VoteAverage    float64 `json:"vote_average"`
	Status         string  `json:"status"` // e.g. "Ended", "Returning Series"
	Genres         []struct {
		Name string `json:"name"`
	} `json:"genres"`
	ExternalIDs struct {
		IMDbID string `json:"imdb_id"`
		TVDBID int    `json:"tvdb_id"`
	} `json:"external_ids"`
	Seasons []SeasonSummary `json:"seasons"`
	Credits Credits         `json:"credits"`
	// CreatedBy is the show's creators, shown where a movie shows its directors.
	CreatedBy []struct {
		Name string `json:"name"`
	} `json:"created_by"`
	ContentRatings struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
}

// SeasonSummary is a season as listed in a show's details.
type SeasonSummary struct {
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episode_count"`
}

// Season is one season with its episodes.
type Season struct {
	SeasonNumber int       `json:"season_number"`
	Name         string    `json:"name"`
	Overview     string    `json:"overview"`
	PosterPath   string    `json:"poster_path"`
	AirDate      string    `json:"air_date"`
	Episodes     []Episode `json:"episodes"`
	// Source is where the details came from when not TMDb ("tvdb").
	Source string `json:"-"`
}

// Episode is one episode of a season.
type Episode struct {
	ID            int     `json:"id"`
	SeasonNumber  int     `json:"season_number"`
	EpisodeNumber int     `json:"episode_number"`
	Name          string  `json:"name"`
	Overview      string  `json:"overview"`
	AirDate       string  `json:"air_date"`
	Runtime       int     `json:"runtime"` // minutes
	StillPath     string  `json:"still_path"`
	VoteAverage   float64 `json:"vote_average"`
}

// AsMovie maps the show's fields onto a Movie, so shows are stored in the
// same title columns: name, first air date as release date, typical episode
// runtime, posters and genres.
func (s Show) AsMovie() Movie {
	m := Movie{
		ID: s.ID, IMDbID: s.ExternalIDs.IMDbID, Title: s.Name, OriginalTitle: s.OriginalName,
		Overview: s.Overview, Tagline: s.Tagline, ReleaseDate: s.FirstAirDate,
		PosterPath: s.PosterPath, BackdropPath: s.BackdropPath, VoteAverage: s.VoteAverage,
		Credits: Credits{Cast: s.Credits.Cast},
	}
	for _, c := range s.CreatedBy {
		m.Credits.Crew = append(m.Credits.Crew, CrewMember{Name: c.Name, Job: "Director"})
	}
	if len(s.EpisodeRunTime) > 0 {
		m.Runtime = s.EpisodeRunTime[0]
	}
	for _, r := range s.ContentRatings.Results {
		if c := strings.TrimSpace(r.Rating); c != "" && r.Country != "" {
			m.TVRatings = append(m.TVRatings, AgeRating{Country: strings.ToUpper(r.Country), Rating: c})
		}
	}
	for _, g := range s.Genres {
		m.Genres = append(m.Genres, struct {
			Name string `json:"name"`
		}{g.Name})
	}
	return m
}

// SearchTV searches shows by name, optionally narrowed to the year the show
// first aired (0 = any). Results use SearchResult's fields: Title is the
// show's name and ReleaseDate its first air date.
func (c *Client) SearchTV(ctx context.Context, query string, year int) ([]SearchResult, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	if year > 0 {
		q.Set("first_air_date_year", strconv.Itoa(year))
	}
	var out struct {
		Results []struct {
			ID           int     `json:"id"`
			Name         string  `json:"name"`
			OriginalName string  `json:"original_name"`
			FirstAirDate string  `json:"first_air_date"`
			Popularity   float64 `json:"popularity"`
			Overview     string  `json:"overview"`
			PosterPath   string  `json:"poster_path"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/search/tv", q, &out); err != nil {
		return nil, err
	}
	res := make([]SearchResult, 0, len(out.Results))
	for _, r := range out.Results {
		res = append(res, SearchResult{ID: r.ID, Title: r.Name, OriginalTitle: r.OriginalName, ReleaseDate: r.FirstAirDate, Popularity: r.Popularity,
			Overview: r.Overview, PosterPath: r.PosterPath})
	}
	return res, nil
}

// TV fetches a show's details, including its IMDb ID and season list.
func (c *Client) TV(ctx context.Context, id int) (Show, error) {
	var s Show
	err := c.get(ctx, "/tv/"+strconv.Itoa(id), url.Values{"append_to_response": {"external_ids,credits,content_ratings"}}, &s)
	return s, err
}

// Season fetches one season of a show with all its episodes.
func (c *Client) Season(ctx context.Context, showID, season int) (Season, error) {
	var s Season
	err := c.get(ctx, "/tv/"+strconv.Itoa(showID)+"/season/"+strconv.Itoa(season), url.Values{}, &s)
	return s, err
}

// EpisodeGroupTypes names TMDb's kinds of episode group (alternative
// episode orders).
var EpisodeGroupTypes = map[int]string{
	1: "Original air date", 2: "Absolute", 3: "DVD", 4: "Digital", 5: "Story arc", 6: "Production", 7: "TV",
}

// EpisodeGroupSummary is an alternative episode order of a show.
type EpisodeGroupSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         int    `json:"type"`
	EpisodeCount int    `json:"episode_count"`
	GroupCount   int    `json:"group_count"`
}

// EpisodeGroups lists a show's alternative episode orders.
func (c *Client) EpisodeGroups(ctx context.Context, showID int) ([]EpisodeGroupSummary, error) {
	var out struct {
		Results []EpisodeGroupSummary `json:"results"`
	}
	err := c.get(ctx, "/tv/"+strconv.Itoa(showID)+"/episode_groups", url.Values{}, &out)
	return out.Results, err
}

// EpisodeGroup is an alternative order: groups (seasons) of episodes, each
// with its place in the group.
type EpisodeGroup struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Groups []struct {
		Name     string `json:"name"`
		Order    int    `json:"order"`
		Episodes []struct {
			Episode
			Order int `json:"order"`
		} `json:"episodes"`
	} `json:"groups"`
}

// EpisodeGroupDetails fetches an alternative order with its episodes.
func (c *Client) EpisodeGroupDetails(ctx context.Context, id string) (EpisodeGroup, error) {
	var g EpisodeGroup
	err := c.get(ctx, "/tv/episode_group/"+url.PathEscape(id), url.Values{}, &g)
	return g, err
}

// Seasons turns the group into seasons as the files number them: each
// group is a season (its order), each episode its place in it, from 1.
func (g EpisodeGroup) Seasons() []Season {
	out := make([]Season, 0, len(g.Groups))
	for _, grp := range g.Groups {
		s := Season{SeasonNumber: grp.Order, Name: grp.Name}
		for _, e := range grp.Episodes {
			ep := e.Episode
			ep.SeasonNumber, ep.EpisodeNumber = grp.Order, e.Order+1
			s.Episodes = append(s.Episodes, ep)
		}
		out = append(out, s)
	}
	return out
}
