package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Fix English translates the English words in the part of a summary that is
// selected in its preview, and leaves the rest of the summary byte for byte
// as it is. The preview shows text, not Markdown, so the selection is first
// traced back to the Markdown it came from, as one or more fragments that
// never cut through Markdown syntax. Each is translated on its own and put
// back in its place.

// FixEnglishPrompt asks the model to turn the English words in a selected
// part of a Chinese summary into Chinese, and to change nothing else.
const FixEnglishPrompt = "The PARAGRAPH below comes from a summary written in Chinese, but its SELECTED TEXT still contains English words or phrases. " +
	"Rewrite the SELECTED TEXT, and only that, so that it reads as natural Chinese within the paragraph: replace every English word or phrase with its usual Chinese equivalent.\n\n" +
	"Keep in English only what has no usual Chinese form: names of people, companies and products, widely used acronyms such as AI or GPU, code, file names and URLs. " +
	"Change nothing else: keep the meaning, the wording, the punctuation and the Markdown formatting exactly as they are.\n\n" +
	"Reply with the replacement for the SELECTED TEXT only. Do not repeat the rest of the paragraph, and add no preamble, quotes, notes or code fences."

// BuildFixEnglishPrompt sends the instruction, then the paragraph for
// context, then the part of it to rewrite.
func BuildFixEnglishPrompt(paragraph, selected string) string {
	return FixEnglishPrompt + "\n\nPARAGRAPH:\n" + strings.TrimSpace(paragraph) +
		"\n\nSELECTED TEXT:\n" + strings.TrimSpace(selected) + "\n"
}

// hasLatinLetters reports whether s holds any English letter, which is all
// the Fix English action can change.
func hasLatinLetters(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// fixFragment is a range of a summary's Markdown, in bytes, to rewrite, and
// the range of the paragraph around it.
type fixFragment struct {
	start, end         int
	paraStart, paraEnd int
	cell               bool // in a table cell, where a pipe ends the cell
}

// shownBlock is a paragraph, heading or table cell of a summary: the text
// the preview shows for it, and the runes of it each inline takes.
type shownBlock struct {
	block  *parser.Block
	in     []parser.Inline
	text   string
	ranges [][2]int // of each inline
}

// shownBlocks returns the blocks of d that the preview shows as text, in
// order, without the empty ones.
func shownBlocks(d *parser.Document) []shownBlock {
	var out []shownBlock
	for i := 0; i < d.Len(); i++ {
		b := d.Block(i)
		switch b.Kind {
		case parser.Paragraph, parser.Heading, parser.TableCell:
		default:
			continue
		}
		s := shownBlock{block: b, in: d.Inlines(i)}
		s.ranges = make([][2]int, len(s.in))
		var text strings.Builder
		n := 0
		add := func(t string) {
			text.WriteString(t)
			n += utf8.RuneCountInString(t)
		}
		var walk func(from, to int)
		walk = func(from, to int) {
			for k := from; k < to; k = s.in[k].Next {
				start := n
				switch in := &s.in[k]; in.Kind {
				case parser.Emphasis, parser.Strong, parser.Strikethrough, parser.Link:
					walk(k+1, in.Next)
				case parser.SoftBreak:
					add(" ")
				case parser.LineBreak:
					add("\n")
				case parser.Image:
					alt := parser.PlainText(s.in[k+1 : in.Next])
					if alt == "" {
						alt = "image"
					}
					add("[" + alt + "]")
				case parser.FootnoteRef:
					add("[" + in.Text + "]")
				case parser.HTML:
					add(shownHTML(in.Text))
				default:
					add(in.Text)
				}
				s.ranges[k] = [2]int{start, n}
			}
		}
		walk(0, len(s.in))
		s.text = text.String()
		if s.text != "" {
			out = append(out, s)
		}
	}
	return out
}

// shownHTML is the text the preview shows for an inline HTML tag: none for
// a tag of formatting, which it applies.
func shownHTML(tag string) string {
	name := strings.ToLower(strings.Trim(tag, "<>/ \t\n"))
	if i := strings.IndexAny(name, " \t\n"); i >= 0 {
		name = name[:i]
	}
	switch name {
	case "br":
		return "\n"
	case "b", "strong", "i", "em", "u", "ins", "s", "del", "strike", "code", "kbd", "samp", "mark", "sub", "sup", "small":
		return ""
	}
	return tag
}

// textOffsets returns where each rune of text starts in source, and where
// the last one ends, when source is text but for escapes and entities.
func textOffsets(source, text string) ([]int, bool) {
	offsets := []int{0}
	i := 0
	for len(text) > 0 {
		_, w := utf8.DecodeRuneInString(text)
		switch {
		case i+1 < len(source) && source[i] == '\\' && source[i+1] == text[0] && text[0] < utf8.RuneSelf &&
			(unicode.IsPunct(rune(text[0])) || unicode.IsSymbol(rune(text[0]))):
			i += 2
		case strings.HasPrefix(source[i:], text[:w]) && text[0] != '&':
			i += w
		default:
			n, lit := parser.Entity(source[i:])
			if n > 0 && lit == text[:w] {
				i += n
			} else if strings.HasPrefix(source[i:], text[:w]) {
				i += w
			} else {
				return nil, false
			}
		}
		text = text[w:]
		offsets = append(offsets, i)
	}
	return offsets, i == len(source)
}

// fragments returns the ranges of src that runes [from, to) of the block
// came from. A selection that ends inside emphasis or a link is split at
// its edge, and one is split at line breaks and links, so that rewriting a
// fragment leaves the syntax around it, and every address, alone.
func (s *shownBlock) fragments(src string, from, to int) [][2]int {
	var out [][2]int
	var walk func(a, z int)
	walk = func(a, z int) {
		start, end := -1, 0
		only := -1 // the one container that is all of the fragment
		flush := func() {
			if start >= 0 {
				if only >= 0 {
					walk(only+1, s.in[only].Next)
				} else {
					out = append(out, [2]int{start, end})
				}
			}
			start, only = -1, -1
		}
		extend := func(x, y, container int) {
			if start < 0 {
				start, only = x, container
			} else {
				only = -1
			}
			end = y
		}
		for k := a; k < z; k = s.in[k].Next {
			in, r := &s.in[k], s.ranges[k]
			lo, hi := max(r[0], from), min(r[1], to)
			if lo >= hi {
				flush()
				continue
			}
			whole := lo == r[0] && hi == r[1]
			container := false
			switch in.Kind {
			case parser.SoftBreak, parser.LineBreak, parser.HTML:
				flush()
				continue
			case parser.Emphasis, parser.Strong, parser.Strikethrough, parser.Link:
				container = !in.Auto
			}
			link := slices.ContainsFunc(s.in[k:in.Next], func(n parser.Inline) bool {
				return n.Kind == parser.Link && !n.Auto
			})
			switch {
			case whole && container && !link:
				extend(in.Start, in.End, k)
			case whole && !container:
				extend(in.Start, in.End, -1)
			case container:
				flush()
				walk(k+1, in.Next)
			case in.Kind == parser.Text:
				offsets, ok := textOffsets(src[in.Start:in.End], in.Text)
				if !ok {
					flush()
					continue
				}
				extend(in.Start+offsets[lo-r[0]], in.Start+offsets[hi-r[0]], -1)
			default:
				flush() // part of code, math or an address stays as it is
			}
		}
		flush()
	}
	walk(0, len(s.in))
	return out
}

// selectedFragments traces a selection in the preview of src back to the
// ranges of src that hold its English words.
func selectedFragments(src string, parts []ui.SelectedText) ([]fixFragment, error) {
	blocks := shownBlocks(parser.Parse(src))
	known := make(map[string]bool, len(blocks))
	for i := range blocks {
		known[blocks[i].text] = true
	}
	// Code blocks and the like are selected too, but never rewritten.
	var picked []ui.SelectedText
	for _, p := range parts {
		if known[p.Text] {
			picked = append(picked, p)
		}
	}
	if len(picked) == 0 {
		return nil, errors.New("the selection could not be found in the summary")
	}

	// The selection covers blocks in a row. The same text can be in the
	// summary twice, and guessing could rewrite the wrong one.
	at, found := 0, 0
	for i := 0; i+len(picked) <= len(blocks); i++ {
		if slices.EqualFunc(blocks[i:i+len(picked)], picked, func(b shownBlock, p ui.SelectedText) bool { return b.text == p.Text }) {
			at = i
			found++
		}
	}
	switch {
	case found == 0:
		return nil, errors.New("the selection could not be found in the summary")
	case found > 1:
		return nil, errors.New("the same text is in the summary more than once. Select the line next to it as well")
	}

	var out []fixFragment
	for i, p := range picked {
		b := &blocks[at+i]
		for _, r := range b.fragments(src, p.Start, p.End) {
			if hasLatinLetters(src[r[0]:r[1]]) {
				out = append(out, fixFragment{
					start: r[0], end: r[1],
					paraStart: b.block.Start, paraEnd: b.block.End,
					cell: b.block.Kind == parser.TableCell,
				})
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the selection has no English words to translate")
	}
	return out, nil
}

// fixedText makes a model's answer fit the place of the fragment it
// replaces: on one line, with the fragment's own spaces around it, and
// without the rest of the paragraph or a full stop the model added. It is
// "" when the answer is empty.
func fixedText(src string, f fixFragment, answer string) string {
	old := src[f.start:f.end]
	text := strings.Join(strings.Fields(stripCodeFences(answer)), " ")
	before := strings.TrimSpace(src[f.paraStart:f.start])
	after := strings.TrimSpace(src[f.end:f.paraEnd])
	if len(text) > len(before)+len(after) && strings.HasPrefix(text, before) && strings.HasSuffix(text, after) {
		text = strings.TrimSpace(text[len(before) : len(text)-len(after)])
	}
	if text == "" {
		return ""
	}

	body := strings.TrimSpace(old)
	if last, _ := utf8.DecodeLastRuneInString(body); !unicode.IsPunct(last) {
		if t := strings.TrimRight(text, "。."); t != "" {
			text = t
		}
	}
	if f.cell && !strings.Contains(body, "|") {
		text = strings.ReplaceAll(text, "|", "\\|")
	}
	lead := old[:strings.Index(old, body)]
	return lead + text + old[len(lead)+len(body):]
}

// CanFixEnglish reports whether the selection is one Fix English can work
// on: text with English words in the summary's preview.
func (a *App) CanFixEnglish() bool {
	return a.SelectionSource == "summary" && a.ShowMarkdownRender && hasLatinLetters(a.SelectionText)
}

// StartFixEnglish asks the local LLM to translate the English words in the
// selected part of the current summary, and puts the result in its place.
func (a *App) StartFixEnglish() {
	target := a.CurrentArticle()
	if target == nil || a.AIBusy() || a.LocalLLMPhase != "ready" || !a.CanFixEnglish() {
		return
	}
	a.stopSelectionExplanation()
	delete(a.aiErrors, target)
	src := target.Summary
	fragments, err := selectedFragments(src, a.selectionParts)
	if err != nil {
		a.setAIError(target, fixEnglishError(err))
		return
	}

	a.AIJob = aiJobFixEnglish
	a.AIJobTotal = 1
	a.aiTarget = target
	ctx, cancel := context.WithCancel(context.Background())
	a.aiCancel = cancel
	a.aiRunID++
	runID := a.aiRunID
	stream, healthy, run := a.aiSeams()

	run(func() {
		defer cancel()
		var fixed []string
		var err error
		offline := !healthy()
		if offline {
			err = errors.New("the Local LLM app is not running. Open it first")
		}
		for _, f := range fragments {
			if err != nil {
				break
			}
			var result LocalStreamResult
			result, err = stream(ctx, BuildFixEnglishPrompt(src[f.paraStart:f.paraEnd], src[f.start:f.end]), func(string) {})
			if err == nil {
				text := fixedText(src, f, result.Answer)
				if text == "" {
					err = errors.New("the local LLM returned nothing")
				}
				fixed = append(fixed, text)
			}
		}
		a.updateUI(func() {
			if a.aiRunID != runID {
				return
			}
			if offline {
				a.LocalLLMPhase = "off"
			}
			a.finishFixEnglish(target, src, fragments, fixed, err)
		})
	})
}

// finishFixEnglish puts all the fixed fragments in place, or, when anything
// went wrong, none.
func (a *App) finishFixEnglish(target *Article, src string, fragments []fixFragment, fixed []string, err error) {
	a.aiCancel = nil
	a.endAIJob()
	idx := a.articleIndex(target)
	if idx < 0 {
		return
	}
	if err == nil && target.Summary != src {
		err = errors.New("the summary was edited in the meantime")
	}
	var text string
	if err == nil {
		text = src
		for i := len(fragments) - 1; i >= 0; i-- {
			text = text[:fragments[i].start] + fixed[i] + text[fragments[i].end:]
		}
		if text == src {
			err = errors.New("the local LLM found nothing to translate")
		}
	}
	if err != nil {
		a.setAIError(target, fixEnglishError(err))
		return
	}

	target.Summary = text
	if a.ActiveIdx == idx {
		a.initSummaryDoc(text)
		// The old selection would now cover other words.
		if a.SelectionSource == "summary" {
			a.clearSelectionExplanation()
		}
		a.summaryRevision++
	}
	a.SaveNow()
}

func fixEnglishError(err error) string {
	return fmt.Sprintf("Could not fix the English in the selection: %s.", strings.TrimSuffix(err.Error(), "."))
}
