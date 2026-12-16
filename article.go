package main

type Article struct {
	Title    string `json:"title"`
	FullText string `json:"full_text"`
	Summary  string `json:"summary"`
	Selected bool   `json:"selected,omitempty"`
	// Read is set only by the user, never by opening the article. It is
	// kept with the project's selection in the settings, not in the
	// project's Markdown file.
	Read bool `json:"read,omitempty"`
}
