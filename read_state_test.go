package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func readApp(n int) *App {
	a := &App{Settings: &AppSettings{ProjectStates: map[string]ProjectSelectionState{}}}
	for i := 0; i < n; i++ {
		a.Articles = append(a.Articles, &Article{Title: string(rune('A' + i))})
	}
	a.ArticleListState.Selected = &a.ActiveIdx
	a.ArticleListState.Selection = &a.ChosenArticles
	a.ArticleListState.Label = func(i int) string { return a.Articles[i].Title }
	a.LastActiveIdx = -1
	return a
}

func readFlags(a *App) []bool {
	var flags []bool
	for _, art := range a.Articles {
		flags = append(flags, art.Read)
	}
	return flags
}

func sameFlags(got []bool, want ...bool) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestReadStateMigratesFromActiveArticle checks that a project saved before
// articles could be marked read counts those before the active one as read.
func TestReadStateMigratesFromActiveArticle(t *testing.T) {
	a := readApp(4)
	a.Settings.ProjectStates["P"] = ProjectSelectionState{ActiveIdx: 2}
	a.RestoreProjectSelection("P")

	if got := readFlags(a); !sameFlags(got, true, true, false, false) {
		t.Fatalf("read after migration %v", got)
	}
}

// TestReadStatePersistsAndOpeningDoesNotMarkRead checks that marking read
// is kept with the project, survives an empty list, and that opening an
// article leaves it unread.
func TestReadStatePersistsAndOpeningDoesNotMarkRead(t *testing.T) {
	a := readApp(3)
	a.ActiveProject = "P"
	a.Settings.ProjectStates["P"] = ProjectSelectionState{ActiveIdx: 2}
	a.RestoreProjectSelection("P")

	// Unmark everything: an empty list must not migrate again.
	a.SelectAllArticles()
	a.SetArticlesRead(false)
	a.ChosenArticles.Clear()
	a.SelectArticle(1)
	if got := readFlags(a); !sameFlags(got, false, false, false) {
		t.Fatalf("read %v", got)
	}

	a.ChosenArticles.Add(0)
	a.ChosenArticles.Add(2)
	a.SetArticlesRead(true)

	b := readApp(3)
	b.Settings = a.Settings
	b.RestoreProjectSelection("P")
	if got := readFlags(b); !sameFlags(got, true, false, true) {
		t.Fatalf("read after reload %v", got)
	}
}

// TestReadStateFollowsDeletion checks that deleting an article keeps the
// read marks on the articles that remain.
func TestReadStateFollowsDeletion(t *testing.T) {
	a := readApp(3)
	a.ActiveProject = "P"
	a.Articles[2].Read = true
	a.SelectArticle(0)
	a.ConfirmDeleteChosenArticles() // deletes A, the current article

	if st := a.Settings.ProjectStates["P"]; len(st.Read) != 1 || st.Read[0] != 1 || !st.ReadTracked {
		t.Fatalf("saved read state %+v", st)
	}
}

// TestMarkAsReadFromMenuAndHeader checks the two ways to mark an article.
func TestMarkAsReadFromMenuAndHeader(t *testing.T) {
	a, view := articleListApp()
	tt := ui.NewTester(view, 400, 500)
	rightClickText(t, tt, "Second")
	if err := tt.Click("Mark as Read"); err != nil {
		t.Fatal(err)
	}
	if !a.Articles[1].Read || a.Articles[0].Read {
		t.Fatalf("read %v", readFlags(a))
	}

	h := ui.NewTester(func(c *ui.Context) { a.renderFullTextColumn(c) }, 700, 300)
	if err := h.Click("Mark as Unread"); err != nil {
		t.Fatal(err)
	}
	if a.Articles[1].Read {
		t.Fatal("the header button did not mark the article unread")
	}
}
