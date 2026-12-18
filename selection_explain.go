package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/qingxiang-jia/go-look/apple"
)

const selectionExplanationDelay = 350 * time.Millisecond

// BuildSelectionExplanationPrompt asks for a brief explanation of the
// selected text as it is used in its sentence. The answer stays in the
// language of the text, so a bilingual reader is not sent back to English.
func BuildSelectionExplanationPrompt(selected, sentence string) string {
	var sb strings.Builder
	sb.WriteString("Explain the selected text in the context of the sentence where it appears.\n")
	sb.WriteString("Be very brief: reply with one short sentence of at most 20 words.\n")
	sb.WriteString("Answer in the same language as the sentence.\n")
	sb.WriteString("No preamble, no quotes, no formatting.\n\n")
	sb.WriteString("SELECTED TEXT:\n")
	sb.WriteString(strings.TrimSpace(selected))
	sb.WriteString("\n\nSENTENCE:\n")
	sb.WriteString(strings.TrimSpace(sentence))
	sb.WriteString("\n")
	return sb.String()
}

// selectedTextAndSentence returns the selected text and the sentence around
// its start. A selection across paragraphs keeps its first sentence as the
// context.
func selectedTextAndSentence(parts []ui.SelectedText) (selected, sentence string) {
	if len(parts) == 0 {
		return "", ""
	}

	var pieces []string
	for i, part := range parts {
		runes := []rune(part.Text)
		start, end := part.Start, part.End
		if start < 0 {
			start = 0
		}
		if end > len(runes) {
			end = len(runes)
		}
		if start >= end {
			continue
		}
		pieces = append(pieces, string(runes[start:end]))
		if i == 0 {
			sentence = sentenceAround(part.Text, start, end)
		}
	}

	selected = strings.TrimSpace(strings.Join(pieces, "\n"))
	if sentence == "" && len(parts) > 0 {
		sentence = sentenceAround(parts[0].Text, parts[0].Start, parts[0].End)
	}
	return selected, sentence
}

// sentenceAround returns the sentence holding the rune range [start, end).
// It ends at the usual sentence punctuation, including the full-width marks
// of CJK text, or at a line break.
func sentenceAround(text string, start, end int) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	if end < start {
		end = start
	}
	if end > len(runes) {
		end = len(runes)
	}

	from := start
	for from > 0 && !sentenceBreak(runes[from-1]) {
		from--
	}
	to := end
	for to < len(runes) && !sentenceBreak(runes[to]) {
		to++
	}
	if to < len(runes) && sentenceBreak(runes[to]) {
		to++
	}
	return strings.TrimSpace(string(runes[from:to]))
}

func sentenceBreak(r rune) bool {
	switch r {
	case '.', '!', '?', '…', '。', '！', '？', '\n', '\r':
		return true
	}
	return false
}

func clipRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// briefExplanation keeps a model answer to the short sentence the card asks
// for, even when the model adds a label or another sentence.
func briefExplanation(answer string) string {
	answer = strings.TrimSpace(stripCodeFences(answer))
	answer = strings.Trim(answer, "\"'“”")
	lower := strings.ToLower(answer)
	for _, prefix := range []string{"explanation:", "meaning:", "definition:"} {
		if strings.HasPrefix(lower, prefix) {
			answer = strings.TrimSpace(answer[len(prefix):])
			break
		}
	}

	runes := []rune(answer)
	sentences := 0
	for i, r := range runes {
		if !sentenceEnd(runes, i, r) {
			continue
		}
		sentences++
		if sentences == 2 {
			answer = string(runes[:i+1])
			break
		}
	}
	return strings.TrimSpace(clipRunes(answer, 220))
}

// sentenceEnd reports whether runes[i] ends a sentence. A period inside an
// abbreviation, as in "e.g.", does not.
func sentenceEnd(runes []rune, i int, r rune) bool {
	switch r {
	case '!', '?', '…', '。', '！', '？', '\n', '\r':
		return true
	case '.':
		return i+1 == len(runes) || unicode.IsSpace(runes[i+1])
	}
	return false
}

// observeSelection notices the selection in a pane. In the full text, it
// starts an explanation once the selection settles; in the summary, the
// card asks what to do with it. It is called while the pane builds, so the
// card below it sees the new state in the same frame.
func (a *App) observeSelection(box ui.Element, source string) {
	parts := box.SelectedTexts()
	selected, sentence := selectedTextAndSentence(parts)
	if selected == "" {
		if a.SelectionSource == source {
			a.clearSelectionExplanation()
		}
		return
	}

	key := source + "\x00" + sentence + "\x00" + selected
	if key == a.selectionKey {
		a.selectionParts = parts
		a.selectionDragging = box.Selecting()
		a.maybeStartSelectionExplanation()
		return
	}

	a.clearSelectionExplanation()
	a.SelectionText = selected
	a.SelectionSentence = sentence
	a.SelectionSource = source
	a.selectionKey = key
	a.selectionParts = parts
	a.selectionDragging = box.Selecting()
	a.maybeStartSelectionExplanation()
}

func (a *App) maybeStartSelectionExplanation() {
	if a.SelectionSource == "summary" || a.selectionKey == "" || a.SelectionClosed || a.LocalLLMPhase != "ready" || a.SelectionRunning ||
		a.selectionExplainedKey == a.selectionKey || a.selectionExplainTimer != nil {
		return
	}

	key := a.selectionKey
	a.SelectionError = ""
	a.SelectionExplanation = ""
	a.selectionExplainTimer = time.AfterFunc(selectionExplanationDelay, func() {
		a.updateUI(func() {
			if a.selectionKey != key || a.SelectionClosed {
				return
			}
			a.selectionExplainTimer = nil
			if a.LocalLLMPhase != "ready" {
				return
			}
			a.startSelectionExplanation()
		})
	})
}

func (a *App) startSelectionExplanation() {
	if a.SelectionRunning || a.SelectionText == "" || a.SelectionClosed || a.LocalLLMPhase != "ready" {
		return
	}

	key := a.selectionKey
	selected := a.SelectionText
	sentence := a.SelectionSentence
	ctx, cancel := context.WithCancel(context.Background())
	a.selectionExplainCancel = cancel
	a.selectionExplainRunID++
	runID := a.selectionExplainRunID
	a.SelectionRunning = true
	a.SelectionError = ""
	a.SelectionExplanation = ""

	prompt := BuildSelectionExplanationPrompt(selected, sentence)
	stream, _, run := a.aiSeams()
	run(func() {
		result, err := stream(ctx, prompt, nil)

		a.updateUI(func() {
			if a.selectionExplainRunID != runID {
				return
			}
			a.selectionExplainCancel = nil
			a.SelectionRunning = false
			a.selectionExplainedKey = key

			if err != nil {
				if ctx.Err() == context.Canceled {
					return
				}
				a.SelectionError = fmt.Sprintf("Could not explain the selection: %s", err)
				return
			}

			answer := briefExplanation(result.Answer)
			if answer == "" {
				a.SelectionError = "The local LLM returned no explanation."
				return
			}
			a.SelectionExplanation = answer
		})
	})
}

// stopSelectionExplanation stops any pending or running lookup without
// forgetting the selected text, so a stale answer cannot land.
func (a *App) stopSelectionExplanation() {
	if a.selectionExplainTimer != nil {
		a.selectionExplainTimer.Stop()
		a.selectionExplainTimer = nil
	}
	if a.selectionExplainCancel != nil {
		a.selectionExplainCancel()
		a.selectionExplainCancel = nil
	}
	a.selectionExplainRunID++
	a.SelectionRunning = false
	a.SelectionExplanation = ""
	a.SelectionError = ""
}

func (a *App) clearSelectionExplanation() {
	a.stopSelectionExplanation()
	a.SelectionText = ""
	a.SelectionSentence = ""
	a.SelectionSource = ""
	a.SelectionClosed = false
	a.selectionKey = ""
	a.selectionParts = nil
	a.selectionDragging = false
	a.selectionExplainedKey = ""
}

// closeSelectionExplanation hides the card for the current selection. The
// selection stays as it is, and choosing another segment starts again.
func (a *App) closeSelectionExplanation() {
	a.stopSelectionExplanation()
	a.SelectionClosed = true
}

// renderSelectionExplanation draws the card for the selection under the
// pane where it was made: the latest answer and, in the summary, the
// buttons that act on the selection. Without a selection, it draws nothing.
func (a *App) renderSelectionExplanation(c *ui.Context, source string) {
	if a.SelectionSource != source || a.SelectionText == "" || a.SelectionClosed || a.LocalLLMPhase != "ready" {
		return
	}
	actions := source == "summary"
	if actions && a.selectionDragging {
		return
	}
	t := c.Theme()

	// The card sits in a padded wrapper rather than carrying a margin of its
	// own: a filled element's 100% width does not subtract a margin, so a
	// right margin would push the card past the pane's edge and clip it.
	outer := ui.Column(c).FillWidth().Shrink(0).
		Padding(0, apple.SpaceXL, apple.SpaceXL, apple.SpaceXL)
	outer.Children(func() {
		card := ui.Column(c).AlignItems(ui.Stretch).FillWidth().Shrink(0).Gap(6).
			Padding(apple.SpaceL)
		explanationPanel(t)(card)
		card.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(apple.Space).Children(func() {
				ui.Icon(c, iconSparkle).FontSize(11).Shrink(0).TextColor(t.TextMuted)
				ui.Text(c, "“"+clipRunes(strings.TrimSpace(a.SelectionText), 120)+"”").
					Font(a.CurrentFontFamily()).FontSize(apple.FontSubheadline).
					TextColor(t.TextMuted).SingleLine().Grow(1)

				if actions {
					a.selectionActions(c, t)
				}

				close := ui.ButtonBase(c.Key("close-explanation")).Label("Close explanation").
					Tooltip("Close explanation").Width(20).Height(20).Padding(0).Shrink(0).
					Justify(ui.Center).AlignItems(ui.Center).Radius(t.Radius)
				if close.Hovered() {
					close.Background(t.SurfaceHover)
				}
				close.Children(func() {
					ui.Icon(c, iconClose).FontSize(11).TextColor(t.TextMuted)
				})
				if close.Clicked() {
					a.closeSelectionExplanation()
				}
			})
			if a.SelectionClosed {
				return
			}

			fixing := actions && a.AIJob == aiJobFixEnglish && a.AIWorkingOn(a.CurrentArticle())
			switch {
			case fixing:
				a.selectionProgress(c, t, "Fixing English…")
			case a.SelectionError != "":
				ui.Text(c, a.SelectionError).Font(a.CurrentFontFamily()).
					FontSize(a.CurrentFontSize()).TextColor(t.Danger)
			case a.SelectionExplanation != "":
				ui.Text(c, a.SelectionExplanation).Font(a.CurrentFontFamily()).
					FontSize(a.CurrentFontSize()).LineHeight(1.5).Pretty().TextColor(t.Text)
			case !actions || a.SelectionRunning:
				a.selectionProgress(c, t, "Explaining...")
			}
		})
	})
}

func (a *App) selectionProgress(c *ui.Context, t *ui.Theme, text string) {
	ui.Row(c).AlignItems(ui.Center).Gap(apple.Space).Children(func() {
		ui.Spinner(c)
		ui.Text(c, text).FontSize(a.CurrentFontSize()).TextColor(t.TextMuted)
	})
}

// selectionActions are the buttons for what to do with a selection in the
// summary's preview.
func (a *App) selectionActions(c *ui.Context, t *ui.Theme) {
	if aiButton(c, t, "explain-selection", "Explain", nil,
		"Explain the selection with Local AI", a.SelectionRunning || a.AIJob == aiJobFixEnglish) {
		a.startSelectionExplanation()
	}

	tip := "Translate the English words in the selection into Chinese, in place"
	switch {
	case a.AIBusy():
		tip = "The local LLM is busy"
	case !a.CanFixEnglish():
		tip = "The selection has no English words"
	}
	if aiButton(c, t, "fix-english", "Fix English", nil, tip, a.AIBusy() || !a.CanFixEnglish()) {
		a.StartFixEnglish()
	}
}
