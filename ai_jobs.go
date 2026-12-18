package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// The local LLM does one job at a time: the summaries of one or more
// articles, written one after another, or the fixing of the English left in
// part of one summary (see fix_english.go). While a job runs, no other can start; the article list shows
// which article it is on and which are still waiting.

const (
	aiJobSummary    = "summary"
	aiJobFixEnglish = "fix-english"
)

// AIBusy reports whether a job is using the local LLM.
func (a *App) AIBusy() bool { return a.AIJob != "" }

// AIWorkingOn reports whether the job is on art right now.
func (a *App) AIWorkingOn(art *Article) bool {
	return art != nil && a.aiTarget == art
}

// AIQueued reports whether art waits for its turn in the running job.
func (a *App) AIQueued(art *Article) bool {
	for _, q := range a.aiQueue {
		if q == art {
			return true
		}
	}
	return false
}

// AIError is the last AI failure for art, if any.
func (a *App) AIError(art *Article) string {
	if art == nil {
		return ""
	}
	return a.aiErrors[art]
}

func (a *App) setAIError(art *Article, msg string) {
	if a.aiErrors == nil {
		a.aiErrors = make(map[*Article]string)
	}
	a.aiErrors[art] = msg
}

// AIJobStatus describes the running job for the article list.
func (a *App) AIJobStatus() string {
	switch a.AIJob {
	case aiJobSummary:
		if a.AIJobTotal > 1 {
			return fmt.Sprintf("Summarizing %d of %d", min(a.AIJobDone+1, a.AIJobTotal), a.AIJobTotal)
		}
		return "Summarizing…"
	case aiJobFixEnglish:
		return "Fixing English…"
	}
	return ""
}

// StartAISummary summarizes the current article.
func (a *App) StartAISummary() {
	if cur := a.CurrentArticle(); cur != nil {
		a.startSummaryJob([]*Article{cur})
	}
}

// SummarizeChosenArticles summarizes the chosen articles one at a time, in
// list order, or the current article when none is chosen.
func (a *App) SummarizeChosenArticles() {
	var targets []*Article
	for _, idx := range a.chosenArticleIndexes() {
		targets = append(targets, a.Articles[idx])
	}
	if len(targets) == 0 {
		if cur := a.CurrentArticle(); cur != nil {
			targets = append(targets, cur)
		}
	}
	a.startSummaryJob(targets)
}

func (a *App) startSummaryJob(targets []*Article) {
	if a.AIBusy() || len(targets) == 0 {
		return
	}
	a.clearSelectionExplanation()
	if a.LocalLLMPhase != "ready" {
		a.setAIError(targets[0], "Open the Local LLM app first.")
		return
	}
	for _, t := range targets {
		delete(a.aiErrors, t)
	}
	a.AIJob = aiJobSummary
	a.aiQueue = append([]*Article(nil), targets...)
	a.AIJobDone = 0
	a.AIJobTotal = len(targets)
	a.runNextAIStep()
}

func (a *App) articleIndex(art *Article) int {
	for i, x := range a.Articles {
		if x == art {
			return i
		}
	}
	return -1
}

// aiSeams returns how to ask the local LLM, how to tell whether it is
// there, and how to run a request: the real ones unless a test set others.
func (a *App) aiSeams() (
	stream func(context.Context, string, func(string)) (LocalStreamResult, error),
	healthy func() bool,
	run func(func()),
) {
	stream, healthy, run = a.aiStream, a.aiHealthy, a.aiGo
	if stream == nil {
		stream = StreamLocalSummary
	}
	if healthy == nil {
		healthy = LocalLLMHealthy
	}
	if run == nil {
		run = func(f func()) { go f() }
	}
	return stream, healthy, run
}

// runNextAIStep starts the next article of the job, or ends the job when
// none is left.
func (a *App) runNextAIStep() {
	for len(a.aiQueue) > 0 && a.articleIndex(a.aiQueue[0]) < 0 {
		a.aiQueue = a.aiQueue[1:]
		a.AIJobDone++
	}
	if len(a.aiQueue) == 0 {
		a.endAIJob()
		return
	}

	target := a.aiQueue[0]
	a.aiQueue = a.aiQueue[1:]

	instruction := DefaultSummaryPrompt
	if a.Settings != nil {
		instruction = a.Settings.SummaryPrompt
	}
	prompt := BuildSummaryPrompt(instruction, *target)

	a.aiTarget = target
	a.AISummaryOutput = ""
	ctx, cancel := context.WithCancel(context.Background())
	a.aiCancel = cancel
	a.aiRunID++
	runID := a.aiRunID

	stream, healthy, run := a.aiSeams()

	run(func() {
		if !healthy() {
			a.updateUI(func() {
				if a.aiRunID != runID {
					return
				}
				a.LocalLLMPhase = "off"
				a.finishAIStep(target, "", fmt.Errorf("the Local LLM app is not running. Open it first"), true)
			})
			return
		}

		var answer strings.Builder
		var lastFlush time.Time
		onText := func(chunk string) {
			answer.WriteString(chunk)
			if time.Since(lastFlush) < 100*time.Millisecond {
				return
			}
			lastFlush = time.Now()
			live := liveSummaryText(answer.String())
			a.updateUI(func() {
				if a.aiRunID != runID {
					return
				}
				a.AISummaryOutput = live
			})
		}

		result, err := stream(ctx, prompt, onText)
		if err != nil && ctx.Err() == context.Canceled {
			return
		}
		a.updateUI(func() {
			if a.aiRunID != runID {
				return
			}
			if err != nil {
				a.finishAIStep(target, "", err, false)
				return
			}
			a.finishAIStep(target, summaryFromAnswer(result.Answer), nil, false)
		})
	})
}

// finishAIStep records one article's result and moves the job on. When the
// local LLM is gone, the rest of the job is dropped.
func (a *App) finishAIStep(target *Article, text string, err error, abort bool) {
	a.aiCancel = nil
	a.aiTarget = nil
	a.AISummaryOutput = ""
	a.AIJobDone++

	switch {
	case err != nil:
		a.setAIError(target, fmt.Sprintf("Could not summarize this article: %s", err))
	case strings.TrimSpace(text) == "":
		a.setAIError(target, "The local LLM returned nothing for this article.")
	default:
		// The article may have been deleted, or the project switched,
		// while the model was writing.
		if idx := a.articleIndex(target); idx >= 0 {
			target.Summary = text
			if a.ActiveIdx == idx {
				a.initSummaryDoc(text)
				a.ShowMarkdownRender = true
			}
			a.SaveNow()
		}
	}

	if abort {
		a.aiQueue = nil
	}
	a.runNextAIStep()
}

func (a *App) endAIJob() {
	a.AIJob = ""
	a.aiTarget = nil
	a.aiQueue = nil
	a.AISummaryOutput = ""
	a.AIJobDone = 0
	a.AIJobTotal = 0
}

// cancelAIJob stops the running job, the articles still waiting included.
// Partial text is discarded and every article keeps its previous summary.
func (a *App) cancelAIJob() {
	if a.aiCancel != nil {
		a.aiCancel()
		a.aiCancel = nil
	}
	a.aiRunID++
	a.endAIJob()
}

// dropFromAIJob takes deleted articles out of the running job. If the
// article being worked on is one of them, the job moves on to the next.
func (a *App) dropFromAIJob(deleted map[*Article]bool) {
	if !a.AIBusy() {
		return
	}
	kept := a.aiQueue[:0]
	for _, q := range a.aiQueue {
		if deleted[q] {
			a.AIJobTotal--
		} else {
			kept = append(kept, q)
		}
	}
	a.aiQueue = kept
	for art := range deleted {
		delete(a.aiErrors, art)
	}
	if a.aiTarget != nil && deleted[a.aiTarget] {
		if a.aiCancel != nil {
			a.aiCancel()
			a.aiCancel = nil
		}
		a.aiRunID++
		a.aiTarget = nil
		a.AISummaryOutput = ""
		a.AIJobTotal--
		a.runNextAIStep()
	}
}
