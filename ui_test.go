package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/qingxiang-jia/go-look/apple"
)

// TestMenuFaceUsesTheHIGMenuMaterial checks that menus take the library's
// menu material. In the light appearance that is the HIG's near-white gray,
// not the white text background, which would merge with the cards behind a
// menu and leave it edged only by its shadow.
func TestMenuFaceUsesTheHIGMenuMaterial(t *testing.T) {
	for _, dark := range []bool{false, true} {
		th := appTheme(dark)
		if got, want := menuFace(th), apple.Popover(th).Background; got != want {
			t.Errorf("dark=%v: menu face %v, want the HIG menu material %v", dark, got, want)
		}
	}
}

// articleListApp builds the list of the sidebar, with the menu its rows
// open, and the bare state those need, without files or settings.
func articleListApp() (*App, func(c *ui.Context)) {
	a := &App{
		Articles: []*Article{
			{Title: "First", Summary: "One"},
			{Title: "Second"},
		},
		ActiveIdx: -1,
	}
	a.ArticleListState.Selected = &a.ActiveIdx
	a.ArticleListState.Selection = &a.ChosenArticles
	a.ArticleListState.Label = func(i int) string { return a.Articles[i].Title }

	return a, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(8).Children(func() {
			ui.List(c, &a.ArticleListState, len(a.Articles), func(i int) {
				row := ui.Row(c).Padding(6, 10).Radius(5)
				row.PopoverMenu(a.buildArticleMenu)
				row.Children(func() { ui.Text(c, a.Articles[i].Title) })
			}).Grow(1)
		})
	}
}

// rightClickText right-clicks the center of the first element showing text.
// It clicks by position because a list row's accessibility label is not
// itself the element that takes the context menu.
func rightClickText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no element shows %q: %q", text, tt.Texts())
	}
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// TestArticleMenuActsOnTheRowRightClicked checks that a right-click opens
// the menu of the article under the pointer, choosing it as Finder does.
func TestArticleMenuActsOnTheRowRightClicked(t *testing.T) {
	a, view := articleListApp()
	tt := ui.NewTester(view, 400, 300)

	rightClickText(t, tt, "Second")
	if !tt.HasText("Copy Titles") {
		t.Fatalf("no menu after a right-click: texts %q", tt.Texts())
	}
	for _, item := range []string{"Copy Titles", "Copy Full Text", "Copy Summaries", "Select All", "Clear Selection", "Delete Article…"} {
		if !tt.HasText(item) {
			t.Errorf("the menu has no item %q", item)
		}
	}
	if a.ActiveIdx != 1 || a.ChosenArticles.Len() != 1 || !a.ChosenArticles.Has(1) {
		t.Fatalf("after the right-click: active %d, chosen %d, chosen 1 %v", a.ActiveIdx, a.ChosenArticles.Len(), a.ChosenArticles.Has(1))
	}

	if err := tt.Click("Select All"); err != nil {
		t.Fatal(err)
	}
	if a.ChosenArticles.Len() != 2 {
		t.Fatalf("Select All chose %d articles, want 2", a.ChosenArticles.Len())
	}

	// A right-click on a chosen row keeps the choice, and its menu counts it.
	rightClickText(t, tt, "First")
	if !tt.HasText("Delete 2 Articles…") {
		t.Errorf("the menu does not count the 2 chosen articles: %q", tt.Texts())
	}
	if a.ChosenArticles.Len() != 2 {
		t.Fatalf("a right-click on a chosen row chose %d articles, want 2", a.ChosenArticles.Len())
	}

	if err := tt.Click("Clear Selection"); err != nil {
		t.Fatal(err)
	}
	if a.ChosenArticles.Len() != 0 {
		t.Fatalf("Clear Selection left %d chosen", a.ChosenArticles.Len())
	}

	rightClickText(t, tt, "First")
	if err := tt.Click("Delete Article…"); err != nil {
		t.Fatal(err)
	}
	if !a.ShowDeleteArticleConfirm {
		t.Error("Delete did not ask to confirm")
	}
}

// TestSummaryPreviewMenuIsDrawn checks that right-clicking the summary's
// preview opens a menu drawn in the window with the summary's own action.
func TestSummaryPreviewMenuIsDrawn(t *testing.T) {
	a := &App{
		Articles:           []*Article{{Title: "One", Summary: "hello world"}},
		ActiveIdx:          0,
		ShowMarkdownRender: true,
		mdOpts:             markdown.Options{ShareSelection: true},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 500, 400)

	r, ok := tt.Find("hello world")
	if !ok {
		t.Fatalf("the preview shows no text: %q", tt.Texts())
	}
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	if !tt.HasText("Copy Summary as Markdown") {
		t.Fatalf("the preview's menu is not the one drawn in the window: texts %q", tt.Texts())
	}
	if menu := tt.Menu(); !slices.Contains(menu, "Copy Summary as Markdown") {
		t.Errorf("the drawn menu is %q", menu)
	}
}

// TestAISummaryStreamsIntoSummaryPane checks that the live summary for the
// current article is drawn in the summary column, without a dialog.
func TestAISummaryStreamsIntoSummaryPane(t *testing.T) {
	a := &App{
		Articles:         []*Article{{Title: "First"}},
		ActiveIdx:        0,
		AISummaryArticle: 0,
		AISummaryRunning: true,
		AISummaryOutput:  "A live summary is arriving.",
		LocalLLMPhase:    "ready",
		mdOpts:           markdown.Options{ShareSelection: true},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 700, 400)

	if !tt.HasText("A live summary is arriving.") {
		t.Fatalf("the streamed summary is not shown in the summary pane: %q", tt.Texts())
	}
	if !tt.HasText("Cancel") {
		t.Fatalf("the running summary has no cancel button: %q", tt.Texts())
	}

	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if a.AISummaryArticle != -1 || a.AISummaryRunning || a.AISummaryOutput != "" {
		t.Fatalf("cancelling left the summary running: article %d, running %v, output %q", a.AISummaryArticle, a.AISummaryRunning, a.AISummaryOutput)
	}
}

// TestAISummaryButtonDisabledWhenLocalLLMOff checks that the per-article
// action does nothing while the local model is off.
func TestAISummaryButtonDisabledWhenLocalLLMOff(t *testing.T) {
	a := &App{
		Articles:           []*Article{{Title: "One", Summary: "hello world"}},
		ActiveIdx:          0,
		AISummaryArticle:   -1,
		ShowMarkdownRender: true,
		LocalLLMPhase:      "off",
		mdOpts:             markdown.Options{ShareSelection: true},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 700, 400)

	if !tt.HasText("AI Summary") {
		t.Fatalf("the summary header has no AI Summary button: %q", tt.Texts())
	}
	_ = tt.Click("AI Summary")
	if a.AISummaryError != "" || a.AISummaryArticle != -1 {
		t.Fatalf("the AI Summary button acted while the local LLM was off: error %q, article %d", a.AISummaryError, a.AISummaryArticle)
	}
}

// TestAISummaryButtonDisabledWhileLocalLLMChecks checks that the AI action
// waits for the background status check instead of reporting that the model
// is off.
func TestAISummaryButtonDisabledWhileLocalLLMChecks(t *testing.T) {
	a := &App{
		Articles:           []*Article{{Title: "One", Summary: "hello world"}},
		ActiveIdx:          0,
		AISummaryArticle:   -1,
		ShowMarkdownRender: true,
		LocalLLMPhase:      "checking",
		mdOpts:             markdown.Options{ShareSelection: true},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 900, 400)

	if err := tt.Click("AI Summary"); err != nil {
		t.Fatal(err)
	}
	if a.AISummaryRunning {
		t.Fatal("the AI Summary action started while the local LLM status was still being checked")
	}
	if a.AISummaryError != "" {
		t.Fatalf("the AI Summary action ran while checking: %q", a.AISummaryError)
	}
}

// TestToolbarHasLocalLLMButtonInsteadOfAISummary checks where the controls
// live now: the toolbar shows the local model's status, and the AI Summary
// action lives next to the summary preview toggle.
func TestToolbarHasLocalLLMButtonInsteadOfAISummary(t *testing.T) {
	a := &App{
		Projects:         []string{"One"},
		ActiveProjectIdx: 0,
		AvailableFonts:   []string{"Sans"},
		SelectedFont:     "Sans",
		FontSizeOptions:  []string{"16"},
		SelectedFontSize: "16",
		LocalLLMPhase:    "off",
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderToolbar(c) }, 1600, 60)

	if !tt.HasText("Local LLM") {
		t.Fatalf("the toolbar has no local LLM button: %q", tt.Texts())
	}
	if tt.HasText("AI Summary") {
		t.Errorf("the AI Summary action is still in the toolbar: %q", tt.Texts())
	}
}

// TestToolbarMenusHoldGlobalActions checks where the toolbar's grouped
// actions live: import has its own menu, and More holds the appearance
// toggle and Settings.
func TestToolbarMenusHoldGlobalActions(t *testing.T) {
	a := &App{
		Projects:         []string{"One", "Two"},
		ActiveProject:    "One",
		ActiveProjectIdx: 0,
		AvailableFonts:   []string{"Sans"},
		SelectedFont:     "Sans",
		FontSizeOptions:  []string{"16"},
		SelectedFontSize: "16",
		LocalLLMPhase:    "off",
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderToolbar(c) }, 1600, 60)

	if !tt.HasText("Local LLM") {
		t.Fatalf("the toolbar has no local LLM button: %q", tt.Texts())
	}
	if err := tt.Click("Import"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, item := range []string{"Import HTML…", "Import Markdown Rollup…", "Match Pasted Summaries…"} {
		if !slices.Contains(menu, item) {
			t.Errorf("the import menu does not hold %q: %q", item, menu)
		}
	}

	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	menu = tt.Menu()
	for _, item := range []string{"Dark Mode", "Settings…"} {
		if !slices.Contains(menu, item) {
			t.Errorf("the More menu does not hold %q: %q", item, menu)
		}
	}
}

// TestTypographyPopoverHoldsReadingControls checks that the Aa control in
// the reading pane still holds the font family and size controls.
func TestTypographyPopoverHoldsReadingControls(t *testing.T) {
	a := &App{
		Articles:         []*Article{{Title: "One", FullText: "A passage."}},
		ActiveIdx:        0,
		AvailableFonts:   []string{"Sans"},
		SelectedFont:     "Sans",
		FontSizeOptions:  []string{"16"},
		SelectedFontSize: "16",
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderFullTextColumn(c) }, 700, 500)

	if err := tt.Click("Typography"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Reading Type", "Font", "Size"} {
		if !tt.HasText(want) {
			t.Errorf("the typography popover is missing %q: %q", want, tt.Texts())
		}
	}
}

// TestTypographySizeMenuChangesSize checks the pop-up button in the
// typography popover: a menu of the sizes, checking the one in use.
func TestTypographySizeMenuChangesSize(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := &App{
		Articles:         []*Article{{Title: "One", FullText: "A passage."}},
		ActiveIdx:        0,
		AvailableFonts:   []string{"Sans"},
		SelectedFont:     "Sans",
		FontSizeOptions:  []string{"16", "18", "20"},
		SelectedFontSize: "16",
		Settings:         &AppSettings{FontFamily: "Sans", FontSize: "16"},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderFullTextColumn(c) }, 700, 500)

	if err := tt.Click("Typography"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Font Size"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); !slices.Contains(menu, "18") {
		t.Fatalf("the size menu is %q", menu)
	}
	if err := tt.Click("18"); err != nil {
		t.Fatal(err)
	}
	if a.SelectedFontSize != "18" || a.Settings.FontSize != "18" {
		t.Fatalf("choosing 18 left size %q, saved %q", a.SelectedFontSize, a.Settings.FontSize)
	}
	if !a.TypographyOpen {
		t.Error("choosing a size closed the typography popover")
	}
}

// TestProjectMenuSwitchesAndManagesProjects checks the toolbar's project
// switcher: a pull-down menu of the projects, then their commands.
func TestProjectMenuSwitchesAndManagesProjects(t *testing.T) {
	a := &App{
		Projects:         []string{"One", "Two"},
		ActiveProject:    "One",
		ActiveProjectIdx: 0,
		LocalLLMPhase:    "off",
		Settings:         &AppSettings{},
	}
	tt := ui.NewTester(func(c *ui.Context) { a.renderToolbar(c) }, 900, 60)

	if !tt.HasText("One") {
		t.Fatalf("the project switcher does not name the active project: %q", tt.Texts())
	}
	if err := tt.Click("Project"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, item := range []string{"One", "Two", "New Project…", "Rename Project…", "Delete Project…"} {
		if !slices.Contains(menu, item) {
			t.Errorf("the project menu does not hold %q: %q", item, menu)
		}
	}
}
