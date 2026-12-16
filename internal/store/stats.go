package store

// Count is a labelled number.
type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Facets lists the values available to filter on.
type Facets struct {
	Agents   []Count `json:"agents"`
	Projects []Count `json:"projects"`
	Tags     []Count `json:"tags"`
}

func (s *Store) counts(q string) ([]Count, error) {
	r, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []Count{}
	for r.Next() {
		var c Count
		if err := r.Scan(&c.Name, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, r.Err()
}

// Facets returns agent, project and tag counts.
func (s *Store) Facets() (*Facets, error) {
	var f Facets
	var err error
	if f.Agents, err = s.counts(`SELECT agent, count(*) FROM sessions GROUP BY agent ORDER BY count(*) DESC`); err != nil {
		return nil, err
	}
	if f.Projects, err = s.counts(`SELECT project, count(*) FROM sessions WHERE project<>'' GROUP BY project ORDER BY max(updated_at) DESC`); err != nil {
		return nil, err
	}
	if f.Tags, err = s.counts(`SELECT tag, count(*) FROM tags GROUP BY tag ORDER BY count(*) DESC, tag`); err != nil {
		return nil, err
	}
	return &f, nil
}

// Stats summarises the vault.
type Stats struct {
	Sessions  int     `json:"sessions"`
	Messages  int     `json:"messages"`
	ToolCalls int     `json:"tool_calls"`
	Rescued   int     `json:"rescued"`
	Projects  int     `json:"projects"`
	RawFiles  int     `json:"raw_files"`
	RawBytes  int64   `json:"raw_bytes"`
	Versions  int     `json:"versions"`
	Oldest    string  `json:"oldest"`
	Newest    string  `json:"newest"`
	PerAgent  []Count `json:"per_agent"`
}

// Stats computes vault totals.
func (s *Store) Stats() (*Stats, error) {
	st := &Stats{}
	err := s.db.QueryRow(`SELECT count(*), COALESCE(sum(msg_count),0), COALESCE(sum(tool_count),0), COALESCE(sum(source_present=0),0),
count(DISTINCT NULLIF(project,'')), COALESCE(min(NULLIF(started_at,'')),''), COALESCE(max(updated_at),'') FROM sessions`).
		Scan(&st.Sessions, &st.Messages, &st.ToolCalls, &st.Rescued, &st.Projects, &st.Oldest, &st.Newest)
	if err != nil {
		return nil, err
	}
	if err = s.db.QueryRow(`SELECT count(*), COALESCE(sum(size),0), COALESCE(sum(versions),0) FROM files`).Scan(&st.RawFiles, &st.RawBytes, &st.Versions); err != nil {
		return nil, err
	}
	if st.PerAgent, err = s.counts(`SELECT agent, count(*) FROM sessions GROUP BY agent ORDER BY agent`); err != nil {
		return nil, err
	}
	return st, nil
}

// Day is one bucket of the activity timeline.
type Day struct {
	Day    string         `json:"day"`
	Agents map[string]int `json:"agents"`
	Total  int            `json:"total"`
}

// Timeline returns sessions per day (by last activity) for the filter,
// ignoring its free-text query and pagination.
func (s *Store) Timeline(f Filter) ([]Day, error) {
	f.Query = ""
	where, args := f.where()
	r, err := s.db.Query(`SELECT substr(s.updated_at,1,10) d, s.agent, count(*) FROM sessions s WHERE s.updated_at<>'' AND `+where+` GROUP BY d, s.agent ORDER BY d`, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := []Day{}
	for r.Next() {
		var d, a string
		var n int
		if err := r.Scan(&d, &a, &n); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Day != d {
			out = append(out, Day{Day: d, Agents: map[string]int{}})
		}
		out[len(out)-1].Agents[a] += n
		out[len(out)-1].Total += n
	}
	return out, r.Err()
}
