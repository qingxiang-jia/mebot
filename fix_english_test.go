package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// selectIn is the selection of sub in the block that shows text.
func selectIn(text, sub string) ui.SelectedText {
	i := strings.Index(text, sub)
	start := len([]rune(text[:i]))
	return ui.SelectedText{Text: text, Start: start, End: start + len([]rune(sub))}
}

func TestSelectedFragments(t *testing.T) {
	cases := []struct {
		name, src string
		parts     []ui.SelectedText
		want      []string
	}{
		{"a word", "这个 model 很强，那个 model 很弱。",
			[]ui.SelectedText{{Text: "这个 model 很强，那个 model 很弱。", Start: 15, End: 20}}, []string{"model"}},
		{"whole bold with text", "用 **deep learning** 的 model。",
			[]ui.SelectedText{selectIn("用 deep learning 的 model。", "deep learning 的 model")}, []string{"**deep learning** 的 model"}},
		{"bold alone keeps its marks", "用 **deep learning** 的。",
			[]ui.SelectedText{selectIn("用 deep learning 的。", "deep learning")}, []string{"deep learning"}},
		{"cut through bold", "用 big **deep learning** 的。",
			[]ui.SelectedText{selectIn("用 big deep learning 的。", "big deep")}, []string{"big ", "deep"}},
		{"link keeps its address", "见 [the report](https://x.com/a) 了。",
			[]ui.SelectedText{selectIn("见 the report 了。", "the report")}, []string{"the report"}},
		{"link within bold", "见 **the [report](https://x.com/a)** 了。",
			[]ui.SelectedText{selectIn("见 the report 了。", "见 the report")}, []string{"the ", "report"}},
		{"escapes and entities", `甲 \* R&amp;D team 乙`,
			[]ui.SelectedText{selectIn("甲 * R&D team 乙", "D team")}, []string{"D team"}},
		{"several blocks", "# 标题 title\n\n- 一 one\n- 二\n- 三 three\n",
			[]ui.SelectedText{selectIn("标题 title", "title"), selectIn("一 one", "一 one"), selectIn("二", "二"), selectIn("三 three", "三 thr")},
			[]string{"title", "一 one", "三 thr"}},
		{"table cell", "| 名 | 值 |\n| --- | --- |\n| 甲 model | 乙 |\n",
			[]ui.SelectedText{selectIn("甲 model", "model")}, []string{"model"}},
	}
	for _, c := range cases {
		got, err := selectedFragments(c.src, c.parts)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var texts []string
		for _, f := range got {
			texts = append(texts, c.src[f.start:f.end])
		}
		if strings.Join(texts, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: fragments %q, want %q", c.name, texts, c.want)
		}
	}

	// The second "model" is the one selected in the first case.
	got, _ := selectedFragments(cases[0].src, cases[0].parts)
	if got[0].start != strings.LastIndex(cases[0].src, "model") {
		t.Error("the first of two equal words was taken for the second")
	}

	if _, err := selectedFragments("model\n\n好\n\nmodel", []ui.SelectedText{selectIn("model", "model")}); err == nil {
		t.Error("a selection that could be either of two paragraphs was guessed")
	}
}

func TestFixedText(t *testing.T) {
	src := "这个 model 很强。"
	i := strings.Index(src, "model")
	f := fixFragment{start: i, end: i + 5, paraEnd: len(src)}
	for answer, want := range map[string]string{
		"模型":             "模型",
		"模型。":            "模型",
		"```\n模型\n```\n": "模型",
		"这个 模型 很强。":      "模型",
		" \n":            "",
	} {
		if got := fixedText(src, f, answer); got != want {
			t.Errorf("fixedText(%q) = %q, want %q", answer, got, want)
		}
	}
	f.start-- // with the space before it
	if got := fixedText(src, f, "模型"); got != " 模型" {
		t.Errorf("the selection's own space was lost: %q", got)
	}
}

// previewApp shows summary in the preview with all of it selected.
func previewApp(t *testing.T, f *fakeLLM, summary, show string) (*App, *ui.Tester) {
	t.Helper()
	a := jobApp(f, "A", "B")
	a.Articles[0].Summary = summary
	a.SelectArticle(0)
	tt := ui.NewTester(func(c *ui.Context) { a.renderSummaryColumn(c) }, 455, 500)
	for _, b := range []string{"Explain", "Fix English"} {
		if tt.HasText(b) {
			t.Fatalf("%s shows without a selection", b)
		}
	}
	r, ok := tt.Find(show)
	if !ok {
		t.Fatalf("no text %q: %q", show, tt.Texts())
	}
	tt.ClickAt(r.X+5, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	return a, tt
}

// TestPreviewSelectionOffersActions checks that a selection in the preview
// asks nothing of the model until a button is clicked.
func TestPreviewSelectionOffersActions(t *testing.T) {
	f := &fakeLLM{reply: func(string) (string, error) { return "一种程序。", nil }}
	a, tt := previewApp(t, f, "一个 model。", "一个 model。")
	if a.selectionExplainTimer != nil || len(f.prompts) != 0 {
		t.Fatal("the selection was explained without asking")
	}
	for _, b := range []string{"Explain", "Fix English", "Close explanation"} {
		r, ok := tt.Find(b)
		if !ok || r.X < 0 || r.X+r.W > 455-24+0.5 {
			t.Fatalf("%s at %+v, found %v", b, r, ok)
		}
	}
	if err := tt.Click("Explain"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(f.prompts) != 1 || !tt.HasText("一种程序。") {
		t.Fatalf("prompts %q, texts %q", f.prompts, tt.Texts())
	}
	if a.Articles[0].Summary != "一个 model。" {
		t.Error("explaining changed the summary")
	}
}

// TestFixEnglishRewritesSelectionInPlace goes through the real preview: each
// paragraph is fixed alone, and the Markdown around the text stays.
func TestFixEnglishRewritesSelectionInPlace(t *testing.T) {
	f := &fakeLLM{reply: func(p string) (string, error) {
		_, sel, _ := strings.Cut(p, "SELECTED TEXT:\n")
		return strings.ReplaceAll(sel, "model", "模型"), nil
	}}
	src := "## 背景 model\n\n* 用 **big model** 的 [model](https://x.com/model)\n* 中文\n\n```\nmodel\n```\n"
	a, tt := previewApp(t, f, src, "背景 model")
	if err := tt.Click("Fix English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The fake rewrites all it is sent, so what stays was never sent: the
	// heading's mark, the bullets, the link's address and the code.
	want := "## 背景 模型\n\n* 用 **big 模型** 的 [模型](https://x.com/model)\n* 中文\n\n```\nmodel\n```\n"
	if got := a.Articles[0].Summary; got != want {
		t.Errorf("summary %q, want %q (error %q)", got, want, a.AIError(a.Articles[0]))
	}
	if len(f.prompts) != 3 {
		t.Errorf("%d requests, want the heading, the text and the link", len(f.prompts))
	}
	if a.AIBusy() || a.SelectionText != "" || tt.HasText("Fix English") {
		t.Errorf("after the fix: busy %v, selection %q", a.AIBusy(), a.SelectionText)
	}
}

func TestFixEnglishLeavesSummaryOnTrouble(t *testing.T) {
	const src = "一个 model。"
	f := &fakeLLM{reply: func(string) (string, error) { return "", errors.New("boom") }}
	a, tt := previewApp(t, f, src, src)
	_ = tt.Click("Fix English")
	if a.Articles[0].Summary != src || !strings.Contains(a.AIError(a.Articles[0]), "boom") || a.AIBusy() {
		t.Fatalf("summary %q, error %q", a.Articles[0].Summary, a.AIError(a.Articles[0]))
	}

	// An edit, a cancel and another job while the model works.
	g := &fakeLLM{hold: true, reply: func(string) (string, error) { return "一个模型。", nil }}
	a, tt = previewApp(t, g, src, src)
	_ = tt.Click("Fix English")
	if !a.AIBusy() || !tt.HasText("Fixing English…") || !tt.HasText(src) {
		t.Fatalf("while fixing: busy %v, texts %q", a.AIBusy(), tt.Texts())
	}
	a.SummarizeChosenArticles()
	if a.AIJob != aiJobFixEnglish {
		t.Fatal("a summary started during the fix")
	}
	a.Articles[0].Summary = "改过了"
	g.pending()
	if a.Articles[0].Summary != "改过了" || a.AIError(a.Articles[0]) == "" {
		t.Fatalf("an edited summary became %q", a.Articles[0].Summary)
	}

	h := &fakeLLM{hold: true, reply: g.reply}
	a, tt = previewApp(t, h, src, src)
	_ = tt.Click("Fix English")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	h.pending()
	if a.Articles[0].Summary != src || a.AIBusy() {
		t.Fatalf("a cancelled fix left %q", a.Articles[0].Summary)
	}
}

func TestFixEnglishDisabledWithoutEnglish(t *testing.T) {
	f := &fakeLLM{reply: func(string) (string, error) { return "x", nil }}
	_, tt := previewApp(t, f, "全是中文。", "全是中文。")
	_ = tt.Click("Fix English")
	if len(f.prompts) != 0 {
		t.Fatal("Fix English ran on a selection with no English")
	}
}

// TestShownBlocksMatchThePreview guards the one assumption behind tracing a
// selection: that the app derives the same text the preview shows.
func TestShownBlocksMatchThePreview(t *testing.T) {
	src := "# A *b* `c`\n\nline one\nline two  \nthree &amp; \\* <b>x</b> ~~y~~ @me #12\n\n> quote $z$ <https://x.com>\n\n| h | i |\n|---|---|\n| **j** | k\\|l |\n\n1. m\n"
	f := &fakeLLM{reply: func(string) (string, error) { return "", nil }}
	a, _ := previewApp(t, f, src, "A b c")
	blocks := shownBlocks(parser.Parse(src))
	if len(blocks) != len(a.selectionParts) {
		t.Fatalf("%d blocks, %d shown", len(blocks), len(a.selectionParts))
	}
	for i, p := range a.selectionParts {
		if blocks[i].text != p.Text {
			t.Errorf("block %d: %q, shown as %q", i, blocks[i].text, p.Text)
		}
	}
}
