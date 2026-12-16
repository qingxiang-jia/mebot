package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// fakeLLM answers each prompt with a reply chosen by the test, and records
// the prompts in the order they were sent.
type fakeLLM struct {
	prompts []string
	reply   func(prompt string) (string, error)
	// hold, when set, keeps the first request open until release is
	// called, so a test can look at the app while the model works.
	hold    bool
	pending func()
}

func (f *fakeLLM) stream(ctx context.Context, prompt string, onText func(string)) (LocalStreamResult, error) {
	f.prompts = append(f.prompts, prompt)
	answer, err := f.reply(prompt)
	return LocalStreamResult{Answer: answer}, err
}

// jobApp is an app whose AI job runs synchronously on fake answers.
func jobApp(f *fakeLLM, titles ...string) *App {
	a := &App{
		LocalLLMPhase: "ready",
		Settings:      &AppSettings{SummaryPrompt: "Summarize."},
		mdOpts:        markdown.Options{ShareSelection: true},
		aiHealthy:     func() bool { return true },
		aiStream:      f.stream,
	}
	a.aiGo = func(run func()) {
		if f.hold && f.pending == nil {
			f.pending = run
			return
		}
		run()
	}
	for _, title := range titles {
		a.Articles = append(a.Articles, &Article{Title: title, FullText: "Body of " + title})
	}
	a.ArticleListState.Selected = &a.ActiveIdx
	a.ArticleListState.Selection = &a.ChosenArticles
	a.ArticleListState.Label = func(i int) string { return a.Articles[i].Title }
	a.LastActiveIdx = -1
	a.SelectArticle(0)
	return a
}

func titleOf(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if t, ok := strings.CutPrefix(line, "Title: "); ok {
			return t
		}
	}
	return ""
}

// TestSummarizeChosenArticlesRunsOneAtATime checks that a batch summarizes
// the chosen articles in list order and leaves the others alone.
func TestSummarizeChosenArticlesRunsOneAtATime(t *testing.T) {
	f := &fakeLLM{reply: func(p string) (string, error) {
		return "# " + titleOf(p) + "\n\nSummary of " + titleOf(p), nil
	}}
	a := jobApp(f, "A", "B", "C")
	a.ChosenArticles.Add(2)
	a.ChosenArticles.Add(0)

	a.SummarizeChosenArticles()

	if len(f.prompts) != 2 || titleOf(f.prompts[0]) != "A" || titleOf(f.prompts[1]) != "C" {
		t.Fatalf("prompts sent for %d articles, want A then C: %q", len(f.prompts), f.prompts)
	}
	if a.Articles[0].Summary != "Summary of A" || a.Articles[2].Summary != "Summary of C" {
		t.Errorf("summaries %q and %q", a.Articles[0].Summary, a.Articles[2].Summary)
	}
	if a.Articles[1].Summary != "" {
		t.Errorf("an article not chosen was summarized: %q", a.Articles[1].Summary)
	}
	if a.AIBusy() {
		t.Errorf("the job did not end: %q", a.AIJob)
	}
}

// TestAIJobBlocksOtherRequests checks that nothing else can ask the local
// LLM while a job runs, and that the list shows where the job is.
func TestAIJobBlocksOtherRequests(t *testing.T) {
	f := &fakeLLM{hold: true, reply: func(p string) (string, error) { return "# T\n\nDone", nil }}
	a := jobApp(f, "A", "B", "C")
	a.ChosenArticles.Add(0)
	a.ChosenArticles.Add(1)
	a.SummarizeChosenArticles()

	if !a.AIWorkingOn(a.Articles[0]) || !a.AIQueued(a.Articles[1]) {
		t.Fatalf("job on A %v, B waiting %v", a.AIWorkingOn(a.Articles[0]), a.AIQueued(a.Articles[1]))
	}
	if got := a.AIJobStatus(); got != "Summarizing 1 of 2" {
		t.Errorf("status %q", got)
	}

	// Another article, chosen while the job runs, cannot start its own.
	a.SelectArticle(2)
	if !a.AIBusy() {
		t.Fatal("choosing another article stopped the job")
	}
	a.StartAISummary()
	a.Articles[2].Summary = "Some English words"
	a.StartFixEnglish()
	if a.AIQueued(a.Articles[2]) || a.AIWorkingOn(a.Articles[2]) {
		t.Fatal("a second request joined the running job")
	}

	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 900, 400)
	_ = tt.Click("AI Summary")
	_ = tt.Click("Fix English")
	if a.AIWorkingOn(a.Articles[2]) || a.AIQueued(a.Articles[2]) {
		t.Fatal("the summary header started a request while the job ran")
	}

	run := f.pending
	f.hold = false
	run()
	if a.AIBusy() || a.Articles[0].Summary != "Done" || a.Articles[1].Summary != "Done" {
		t.Fatalf("job %q, summaries %q, %q", a.AIJob, a.Articles[0].Summary, a.Articles[1].Summary)
	}
}

// TestAIJobErrorMovesOnAndOfflineStops checks that one failed article does
// not stop the batch, but a missing local LLM does.
func TestAIJobErrorMovesOnAndOfflineStops(t *testing.T) {
	f := &fakeLLM{reply: func(p string) (string, error) {
		if titleOf(p) == "A" {
			return "", errors.New("boom")
		}
		return "# T\n\nOK", nil
	}}
	a := jobApp(f, "A", "B")
	a.SelectAllArticles()
	a.SummarizeChosenArticles()
	if !strings.Contains(a.AIError(a.Articles[0]), "boom") || a.Articles[1].Summary != "OK" {
		t.Fatalf("error %q, B summary %q", a.AIError(a.Articles[0]), a.Articles[1].Summary)
	}

	g := &fakeLLM{reply: func(string) (string, error) { return "# T\n\nOK", nil }}
	b := jobApp(g, "A", "B")
	b.aiHealthy = func() bool { return false }
	b.SelectAllArticles()
	b.SummarizeChosenArticles()
	if len(g.prompts) != 0 || b.AIBusy() || b.LocalLLMPhase != "off" {
		t.Fatalf("prompts %d, busy %v, phase %q", len(g.prompts), b.AIBusy(), b.LocalLLMPhase)
	}
	if b.AIError(b.Articles[0]) == "" || b.AIError(b.Articles[1]) != "" {
		t.Errorf("errors %q / %q", b.AIError(b.Articles[0]), b.AIError(b.Articles[1]))
	}
}

// TestDeletingArticlesKeepsTheJob checks that deleting an article drops it
// from the job and the rest still run.
func TestDeletingArticlesKeepsTheJob(t *testing.T) {
	f := &fakeLLM{hold: true, reply: func(p string) (string, error) { return "# T\n\n" + titleOf(p), nil }}
	a := jobApp(f, "A", "B", "C")
	a.SelectAllArticles()
	a.SummarizeChosenArticles()
	run := f.pending
	f.hold = false

	a.ChosenArticles.Clear()
	a.ChosenArticles.Add(1)
	a.ConfirmDeleteChosenArticles()
	run() // A's answer arrives after the deletion.

	if a.AIBusy() || a.Articles[0].Summary != "A" || a.Articles[1].Summary != "C" {
		t.Fatalf("job %q, summaries %q, %q", a.AIJob, a.Articles[0].Summary, a.Articles[1].Summary)
	}
	for _, p := range f.prompts {
		if titleOf(p) == "B" {
			t.Fatal("the deleted article was still summarized")
		}
	}
}

// TestFixEnglishRewritesSummaryKeepingHeading checks that fixing sends the
// summary, not the article, and keeps the summary's own heading.
func TestFixEnglishRewritesSummaryKeepingHeading(t *testing.T) {
	f := &fakeLLM{reply: func(string) (string, error) {
		return "```markdown\n## 背景\n\n这是一个模型。\n```", nil
	}}
	a := jobApp(f, "A")
	a.Articles[0].Summary = "## 背景\n\n这是一个 model。"
	a.SelectArticle(0)
	a.ShowMarkdownRender = true

	a.StartFixEnglish()

	if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "这是一个 model。") || strings.Contains(f.prompts[0], "Body of A") {
		t.Fatalf("prompts %q", f.prompts)
	}
	if got := a.Articles[0].Summary; got != "## 背景\n\n这是一个模型。" {
		t.Errorf("summary %q", got)
	}
}

// TestFixEnglishDisabledWithoutEnglish checks the button does nothing for a
// summary with no English letters.
func TestFixEnglishDisabledWithoutEnglish(t *testing.T) {
	f := &fakeLLM{reply: func(string) (string, error) { return "x", nil }}
	a := jobApp(f, "A")
	a.Articles[0].Summary = "全是中文。"
	a.SelectArticle(0)
	a.ShowMarkdownRender = true

	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 900, 400)
	if !tt.HasText("Fix English") {
		t.Fatalf("no Fix English button: %q", tt.Texts())
	}
	_ = tt.Click("Fix English")
	if len(f.prompts) != 0 {
		t.Fatal("Fix English ran on a summary with no English")
	}
}

// TestArticleListShowsAIJob checks that the sidebar marks the article being
// summarized and the ones waiting, and offers to stop the job.
func TestArticleListShowsAIJob(t *testing.T) {
	f := &fakeLLM{hold: true, reply: func(string) (string, error) { return "# T\n\nOK", nil }}
	a := jobApp(f, "A", "B", "C")
	a.SelectAllArticles()
	a.SummarizeChosenArticles()

	tt := ui.NewTester(func(c *ui.Context) { a.renderArticleSidebar(c) }, 300, 500)
	for _, want := range []string{"Summarizing 1 of 3", "Waiting", "Stop"} {
		if !tt.HasText(want) {
			t.Fatalf("the sidebar does not show %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	if a.AIBusy() || a.AIQueued(a.Articles[1]) {
		t.Fatal("Stop left the job running")
	}
}
