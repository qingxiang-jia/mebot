package main

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/qingxiang-jia/go-look/apple"
	"github.com/qingxiang-jia/go-look/apple/kit"
)

// This file is mebot's Apple HIG surface. The palette and metrics come from
// go-look/apple; the layout and controls come from go-look/apple/kit. The
// app's behavior stays in main.go: this file only decides where the existing
// projects, articles, menus, summaries and dialogs live.

var (
	iconFolder  = kit.MustPhosphor("folder")
	iconInbox   = kit.MustPhosphor("inbox")
	iconShare   = kit.MustPhosphor("share")
	iconMore    = kit.MustPhosphor("more")
	iconCompose = kit.MustPhosphor("compose")

	iconChevron = kit.Icon(`<path d="M6.5 9.5 12 15l5.5-5.5"/>`)
	iconCheck   = kit.Icon(`<path d="M5 12.5 10 17.5 19 7"/>`)
	iconSparkle = kit.Icon(`<path d="M12 2.8l2.2 7L21.2 12l-7 2.2L12 21.2l-2.2-7L2.8 12l7-2.2z"/>`)
	iconClose   = kit.Icon(`<path d="M6 6l12 12M18 6 6 18"/>`)
)

func appTheme(dark bool) *ui.Theme {
	if dark {
		return apple.Dark()
	}
	return apple.Light()
}

func appleInk(t *ui.Theme, name string) ui.Color {
	if c, ok := apple.Extra(name, t); ok {
		return c
	}
	return t.Background
}

// menuFace is the HIG menu material: Apple's near-white gray in the light
// appearance, not the white it would merge with on a white card, and the
// opaque charcoal in the dark. The library's Popover theme carries it.
func menuFace(t *ui.Theme) ui.Color { return apple.Popover(t).Background }

// Menus and popovers float on Liquid Glass, as macOS 26 draws them: the
// kit's GlassPanel for a menu and its Popover for a panel.

// explanationPanel is the docked explanation's surface: the HIG menu
// material with a popover's corner, but opaque and flat, since it sits in
// the pane's flow, where a shadow below it would be cut off by the
// window's edge.
func explanationPanel(t *ui.Theme) func(ui.Element) {
	return func(panel ui.Element) {
		panel.Background(menuFace(t)).Radius(apple.RadiusPopover).BorderWidth(0).NoShadow()
		if t.Dark {
			panel.Border(1, ui.RGBA(255, 255, 255, 0.12))
		}
	}
}

// capsule is the corner that makes a control of the regular height a
// capsule, as macOS 26 shapes its buttons.
const capsule = apple.ControlHeight / 2

func hairline(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
}

// scrollPane fills the remaining height with a scroll view inset from the
// bottom, so its overlay scroll bar keeps its rounded end clear of the
// window's corner instead of running under it.
func scrollPane(c *ui.Context, build func()) {
	body := ui.Column(c).Grow(1).FillWidth().MinHeight(0).Padding(0, 0, apple.SpaceL, 0)
	body.Children(func() {
		ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Children(build)
	})
}

// View is the whole window: the client-side chrome, the article source
// list, the toolbar over the reader, and the two reading panes.
func (a *App) View(c *ui.Context) {
	t := appTheme(a.IsDarkMode)
	c.SetTheme(t)
	c.SetMenuPresentation(ui.PopoverMenus)
	c.Root().Background(ui.Transparent)

	if a.ActiveIdx != a.LastActiveIdx && a.ActiveIdx >= 0 && a.ActiveIdx < len(a.Articles) {
		a.SelectArticle(a.ActiveIdx)
		c.Invalidate()
	}

	kit.WindowFrame(c, t, a.WindowMaximized, func() {
		ui.Split(c, &a.SidebarWidth, func() {
			a.renderArticleSidebar(c)
		}, func() {
			// The toolbar is a uniform bar of the reader's face, as macOS
			// 27 draws one, with no rule between them.
			kit.ToolbarArea(c, t, a.win, a.toolbarOpts(c), func() {
				ui.SplitPercent(c, &a.ReaderPercent, func() {
					a.renderFullTextColumn(c)
				}, func() {
					a.renderSummaryColumn(c)
				}).Grow(1).FillWidth()
			})
		}).Fill()
	})

	a.renderModals(c)
}

// ---------------------------------------------------------------------
// Unified toolbar.

func (a *App) toolbarOpts(c *ui.Context) kit.ToolbarOpts {
	return kit.ToolbarOpts{
		Style:    kit.Compact,
		Leading:  func() { a.projectMenuButton(c) },
		Trailing: func() { a.toolbarItems(c) },
	}
}

// renderToolbar is the toolbar alone, for the tests.
func (a *App) renderToolbar(c *ui.Context) {
	kit.Toolbar(c, c.Theme(), a.win, a.toolbarOpts(c))
}

// toolbarItems are the toolbar's trailing items, grouped on capsules of
// glass by function, as the HIG groups them: the local model's state, the
// ways in and out, and the rest.
func (a *App) toolbarItems(c *ui.Context) {
	t := c.Theme()
	if a.LastSaveError != "" {
		ui.Text(c, "Save Failed").FontSize(apple.FontSubheadline).
			TextColor(t.Danger).Tooltip("Could not save: " + a.LastSaveError)
	} else if a.SettingsError != "" {
		ui.Text(c, "Settings Not Saved").FontSize(apple.FontSubheadline).
			TextColor(t.Danger).Tooltip("Could not save settings: " + a.SettingsError)
	} else if a.IsDirty {
		ui.Text(c, "Saving…").FontSize(apple.FontSubheadline).TextColor(t.Accent)
	} else if a.LastSavedAt != "" {
		ui.Text(c, "Saved "+a.LastSavedAt).FontSize(apple.FontSubheadline).
			TextColor(t.TextMuted)
	}

	kit.ToolbarGroup(c, func() { a.renderLocalLLMButton(c) })
	kit.ToolbarGroup(c, func() {
		a.importMenuButton(c)
		if toolbarButton(c, "export", "Export", iconShare) {
			a.ExportError = ""
			a.ShowExportModal = true
		}
	})
	kit.ToolbarGroup(c, func() {
		kit.ToolbarMenuButton(c, "more", "More", "More", iconMore, a.buildAppMenu)
	})
}

// projectMenuButton is the project switcher in the toolbar's leading edge.
// The title opens a pull-down menu, as a document menu does: the projects
// first, then the commands that change them.
func (a *App) projectMenuButton(c *ui.Context) {
	t := c.Theme()
	b := kit.ToolbarItem(c, "project-switcher", "Project").Tooltip("Switch Project").
		Padding(0, apple.Space).Gap(apple.SpaceXS)
	b.Children(func() {
		ui.Icon(c, iconFolder).FontSize(14).TextColor(t.TextMuted)
		title := a.ActiveProject
		if title == "" {
			title = "Mebot"
		}
		ui.Text(c, title).FontSize(apple.FontBody).FontWeight(600).
			SingleLine().MaxWidth(260).TextColor(t.Text)
		ui.Icon(c, iconChevron).FontSize(9).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(a.buildProjectMenu, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomStart, Self: ui.AnchorTopStart, Panel: kit.GlassPanel(c),
	})
}

func (a *App) buildProjectMenu(m *ui.Menu) {
	if len(a.Projects) == 0 {
		m.Item("No Projects").Disabled(true)
	} else {
		for _, name := range a.Projects {
			if m.Item(name).Radio(name == a.ActiveProject).Chosen() && name != a.ActiveProject {
				a.SwitchProject(name)
			}
		}
	}
	m.Separator()
	if m.Item("New Project…").Chosen() {
		a.NewProjectName = ""
		a.ProjectNameError = ""
		a.ShowNewProjectModal = true
	}
	if m.Item("Rename Project…").Disabled(a.ActiveProject == "").Chosen() {
		a.RenameProjectName = a.ActiveProject
		a.ProjectNameError = ""
		a.ShowRenameProjectModal = true
	}
	if m.Item("Delete Project…").Disabled(a.ActiveProject == "").Danger().Chosen() {
		a.ShowDeleteProjectConfirm = true
	}
}

// toolbarButton is a toolbar item showing a symbol beside its label.
func toolbarButton(c *ui.Context, key, label string, icon *ui.SVG) bool {
	b := kit.ToolbarItem(c, key, label).Padding(0, apple.SpaceL).Gap(6)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14)
		}
		ui.Text(c, label).FontSize(apple.FontBody).SingleLine()
	})
	return b.Clicked()
}

// renderLocalLLMButton shows whether the Local LLM app is running. It only
// reports: that app chooses, loads and unloads the model. Clicking checks
// again right away instead of waiting for the next poll.
func (a *App) renderLocalLLMButton(c *ui.Context) {
	t := c.Theme()
	color := t.Danger
	tip := "Local LLM Is Off; Open the Local LLM App to Use AI"
	label := "Local LLM"
	switch a.LocalLLMPhase {
	case "ready":
		color = t.Success
		tip = "Local LLM Is On at " + LocalLLMBaseURL
	case "checking":
		color = t.Warning
		tip = "Checking Local LLM Status"
		label = "Checking…"
	}

	button := kit.ToolbarItem(c, "llm", label).Tooltip(tip).Padding(0, apple.SpaceL).Gap(6)
	button.Children(func() {
		ui.Row(c).Width(8).Height(8).Radius(4).Background(color)
		ui.Text(c, label).FontSize(apple.FontBody).SingleLine()
	})
	if button.Clicked() {
		a.RefreshLocalLLMStatus()
	}
}

func (a *App) importMenuButton(c *ui.Context) {
	t := c.Theme()
	b := kit.ToolbarItem(c, "import", "Import").Padding(0, apple.SpaceL).Gap(6)
	b.Children(func() {
		ui.Icon(c, iconInbox).FontSize(14).TextColor(t.Text)
		ui.Text(c, "Import").FontSize(apple.FontBody).SingleLine()
		ui.Icon(c, iconChevron).FontSize(9).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(a.buildImportMenu, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: kit.GlassPanel(c),
	})
}

func (a *App) buildImportMenu(m *ui.Menu) {
	if m.Item("Import HTML…").Chosen() {
		a.ImportHTMLFiles()
	}
	if m.Item("Import Markdown Rollup…").Chosen() {
		a.ImportMarkdownFile()
	}
	m.Separator()
	if m.Item("Match Pasted Summaries…").Chosen() {
		a.OpenBatchSummaryModal()
	}
}

func (a *App) buildAppMenu(m *ui.Menu) {
	if m.Item("Dark Mode").Checked(a.IsDarkMode).Chosen() {
		a.ToggleTheme()
	}
	m.Separator()
	if m.Item("Settings…").Chosen() {
		a.OpenSettingsModal()
	}
}

// ---------------------------------------------------------------------
// Article sidebar.

// renderArticleSidebar is the window's leading pane: a source list of the
// active project's articles, under the traffic lights. The project itself
// is chosen from the toolbar, so the sidebar holds only content.
func (a *App) renderArticleSidebar(c *ui.Context) {
	t := c.Theme()
	kit.Sidebar(c, t, a.win, a.SidebarWidth, kit.Compact, nil, func() {
		title := ui.Row(c).FillWidth().Height(28).Shrink(0).
			Padding(0, apple.Space2X).Gap(apple.Space).AlignItems(ui.Center)
		title.Children(func() {
			ui.Text(c, "Articles").FontSize(apple.FontSubheadline).FontWeight(600).
				TextColor(t.TextMuted)
			ui.Row(c).Grow(1)
			if len(a.Articles) > 0 {
				ui.Text(c, fmt.Sprintf("%d", len(a.Articles))).
					FontSize(apple.FontSubheadline).TextColor(t.TextMuted)
			}
		})

		if a.AIBusy() {
			a.renderAIJobStatus(c)
		}

		if len(a.Articles) == 0 {
			empty := ui.Column(c).Grow(1).FillWidth().Padding(apple.Space2X).
				Justify(ui.Center).AlignItems(ui.Center).Gap(apple.Space)
			empty.Children(func() {
				ui.Icon(c, iconInbox).FontSize(28).TextColor(t.TextMuted)
				ui.Text(c, "No Articles").FontSize(apple.FontHeadline).Bold()
				ui.Text(c, "Import an article to begin.").FontSize(apple.FontSubheadline).
					TextColor(t.TextMuted)
			})
			return
		}

		body := ui.Column(c).Grow(1).FillWidth().Padding(0, apple.Space, apple.SpaceL, apple.Space)
		body.Children(func() {
			ui.List(c, &a.ArticleListState, len(a.Articles)).Grow(1).FillWidth().Rows(func(r ui.ListRow) {
				i := r.Index
				if i < 0 || i >= len(a.Articles) {
					return
				}
				active := i == a.ActiveIdx
				chosen := r.Selected()
				row := ui.Row(r.Context).FillWidth().MinHeight(44).
					Padding(apple.Space, apple.SpaceL).AlignItems(ui.Center)
				row.PopoverMenu(a.buildArticleMenu, ui.PopoverMenuOptions{Panel: kit.GlassPanel(c)})
				if active && !chosen {
					// The list paints the multi-selection, but an article
					// chosen at startup has not been through a click yet.
					row.Background(t.Accent).Radius(t.Radius)
				}
				row.Gap(apple.Space)
				row.Children(func() {
					ink, muted := t.Text, t.TextMuted
					if active || chosen {
						ink, muted = t.AccentText, t.AccentText
					}
					// An unread article has a dot before its title, as
					// Mail marks one; a read one keeps the slot empty so
					// the titles stay aligned.
					dot := ui.Row(r.Context).Width(8).Height(8).Radius(4).Shrink(0)
					if !a.Articles[i].Read {
						if active || chosen {
							dot.Background(t.AccentText)
						} else {
							dot.Background(t.Accent)
						}
					}
					title := ui.Text(r.Context, a.Articles[i].Title).FontSize(apple.FontBody).
						MaxLines(2).LineHeight(1.25).TextColor(ink).Grow(1).MinWidth(0)
					if !a.Articles[i].Read {
						title.FontWeight(600)
					}
					a.renderAIRowBadge(r.Context, a.Articles[i], muted)
				})
			})
		})
	})
}

// renderAIJobStatus is the running AI job under the list's title: what it
// does, how far it has come, and a way to stop it.
func (a *App) renderAIJobStatus(c *ui.Context) {
	t := c.Theme()
	bar := ui.Row(c).FillWidth().Height(32).Shrink(0).
		Padding(0, apple.Space2X).Gap(apple.Space).AlignItems(ui.Center)
	bar.Children(func() {
		ui.Spinner(c)
		ui.Text(c, a.AIJobStatus()).FontSize(apple.FontSubheadline).
			TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		if kit.Button(c, "stop-ai-job", "Stop") {
			a.cancelAIJob()
		}
	})
}

// renderAIRowBadge marks an article the AI job is on, waits for, or failed.
func (a *App) renderAIRowBadge(c *ui.Context, art *Article, muted ui.Color) {
	t := c.Theme()
	switch {
	case a.AIWorkingOn(art):
		ui.Spinner(c).Shrink(0)
	case a.AIQueued(art):
		ui.Text(c, "Waiting").FontSize(apple.FontFootnote).TextColor(muted).
			SingleLine().Shrink(0)
	case a.AIError(art) != "":
		ui.Row(c).Width(8).Height(8).Radius(4).Shrink(0).Background(t.Danger).
			Tooltip(a.AIError(art))
	}
}

// ---------------------------------------------------------------------
// Full text.

func (a *App) renderFullTextColumn(c *ui.Context) {
	t := c.Theme()
	current := a.CurrentArticle()

	col := ui.Column(c).Fill().Background(appleInk(t, "Content")).Clip()
	col.Children(func() {
		head := ui.Row(c).FillWidth().Height(44).Shrink(0).
			Padding(0, apple.SpaceXL).Gap(apple.Space).AlignItems(ui.Center)
		head.Children(func() {
			ui.Text(c, "Full Text").FontSize(apple.FontHeadline).Bold().TextColor(t.Text)
			ui.Row(c).Grow(1)
			if current != nil {
				label := "Mark as Read"
				if current.Read {
					label = "Mark as Unread"
				}
				if kit.Button(c, "toggle-read", label) {
					a.SetArticleRead(current, !current.Read)
				}
			}
			a.typographyButton(c)
		})
		hairline(c, t)

		if current == nil {
			empty := ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).
				AlignItems(ui.Center).Gap(apple.Space)
			empty.Children(func() {
				ui.Icon(c, iconCompose).FontSize(30).TextColor(t.TextMuted)
				ui.Text(c, "No Article Selected").FontSize(apple.FontTitle2).FontWeight(600)
				ui.Text(c, "Choose an article from the list.").FontSize(apple.FontBody).
					TextColor(t.TextMuted)
			})
			return
		}

		scrollPane(c, func() {
			content := ui.Column(c).FillWidth().
				Padding(apple.Space2X, 30).Gap(apple.SpaceL)
			content.Children(func() {
				ui.Text(c, current.Title).
					Font(a.CurrentFontFamily()).
					FontSize(a.CurrentFontSize() + 4).
					Bold().Balance().LineHeight(1.22).
					TextColor(t.Text)
				ui.Row(c).Height(apple.SpaceXS)
				// The title is a heading, not part of the passage a
				// selection explains; only the body is selectable.
				box := ui.Column(c).Selectable().FillWidth()
				box.Children(func() {
					ui.Text(c, current.FullText).
						Font(a.CurrentFontFamily()).
						FontSize(a.CurrentFontSize()).
						LineHeight(1.55).
						TextColor(t.Text)
				})
				a.observeSelection(box, "fulltext")
			})
		})

		a.renderSelectionExplanation(c, "fulltext")
	})
}

func (a *App) typographyButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("typography")).Label("Typography").Tooltip("Font and Size").
		Height(24).Padding(0, 7).Shrink(0).Radius(12).
		Justify(ui.Center).AlignItems(ui.Center)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Text(c, "Aa").FontSize(14).FontWeight(600).TextColor(t.Text)
	})
	if b.Clicked() {
		a.TypographyOpen = !a.TypographyOpen
		if a.TypographyOpen {
			a.FontSearch = ""
			a.TypographyJustOpened = true
		}
	}
	kit.Popover(c, b, &a.TypographyOpen, func() {
		panel := ui.Column(c).Width(300 - 2*apple.Space).Padding(apple.SpaceXS).Gap(apple.SpaceL)
		panel.Children(func() {
			ui.Text(c, "Reading Type").FontSize(apple.FontHeadline).Bold().
				TextColor(t.Text)

			preview := ui.Column(c).FillWidth().Gap(2)
			preview.Children(func() {
				ui.Text(c, "The quick brown fox jumps over the lazy dog.").
					Font(a.CurrentFontFamily()).FontSize(a.CurrentFontSize()).
					LineHeight(1.35).MaxLines(6).TextColor(t.Text)
				ui.Text(c, fmt.Sprintf("%s · %s pt", a.SelectedFont, a.SelectedFontSize)).
					FontSize(apple.FontFootnote).TextColor(t.TextMuted)
			})

			ui.Column(c).FillWidth().Gap(apple.Space).Children(func() {
				ui.Text(c, "Font").FontSize(apple.FontBody).TextColor(t.Text)
				a.fontChooser(c)
			})

			row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(apple.SpaceL)
			row.Children(func() {
				ui.Text(c, "Size").FontSize(apple.FontBody).Grow(1)
				a.fontSizeMenuButton(c)
			})
		})
	})
}

// fontSizeMenuButton is the size control in the typography popover: a pop-up
// button, as the HIG's mutually exclusive choices are, whose menu checks the
// size in use.
func (a *App) fontSizeMenuButton(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("font-size")).Label("Font Size").
		Width(88).Height(apple.ControlHeight).Padding(0, apple.Space).
		Shrink(0).Justify(ui.SpaceBetween).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Radius(capsule)
	b.Children(func() {
		ui.Text(c, a.SelectedFontSize).FontSize(apple.FontBody).TextColor(t.Text)
		ui.Icon(c, iconChevron).FontSize(9).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, size := range a.FontSizeOptions {
			if m.Item(size).Radio(size == a.SelectedFontSize).Chosen() && size != a.SelectedFontSize {
				a.SelectedFontSize = size
				a.Settings.FontSize = size
				a.saveSettings()
			}
		}
	}, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: kit.GlassPanel(c),
	})
}

// ---------------------------------------------------------------------
// Summary.

func (a *App) renderSummaryColumn(c *ui.Context) {
	t := c.Theme()
	current := a.CurrentArticle()
	running := a.AIWorkingOn(current)
	busy := a.AIBusy()
	llmReady := a.LocalLLMPhase == "ready"

	col := ui.Column(c).Fill().Background(appleInk(t, "Content")).Clip()
	col.Children(func() {
		wasPreview := a.ShowMarkdownRender
		head := ui.Row(c).FillWidth().Height(44).Shrink(0).
			Padding(0, apple.SpaceXL).Gap(apple.Space).AlignItems(ui.Center)
		head.Children(func() {
			ui.Text(c, "Summary").FontSize(apple.FontHeadline).Bold().TextColor(t.Text)
			if running {
				ui.Spinner(c)
			}
			ui.Row(c).Grow(1)

			ui.Text(c, "Preview").FontSize(apple.FontSubheadline).TextColor(t.TextMuted)
			kit.Switch(c, &a.ShowMarkdownRender).Label("Preview")

			if running {
				// Cancel stops the whole job, the articles waiting included.
				if kit.Button(c, "cancel-ai", "Cancel") {
					a.cancelAIJob()
				}
				return
			}

			hasEnglish := current != nil && hasLatinLetters(current.Summary)
			fixTip := "Translate the English words left in this Chinese summary with Local AI"
			switch {
			case !llmReady:
				fixTip = "Open the Local LLM app to fix summaries"
			case busy:
				fixTip = "The local LLM is busy with another article"
			case current == nil:
				fixTip = "Select an article"
			case !hasEnglish:
				fixTip = "This summary has no English words"
			}
			fixDisabled := !llmReady || busy || !hasEnglish
			if aiHeaderButton(c, t, "fix-english", "Fix English", nil, fixTip, fixDisabled) {
				a.StartFixEnglish()
			}

			aiTip := "Generate a summary for this article with Local AI"
			switch {
			case !llmReady:
				aiTip = "Open the Local LLM app to generate summaries"
			case busy:
				aiTip = "The local LLM is busy with another article"
			case current == nil:
				aiTip = "Select an article to summarize"
			}
			if aiHeaderButton(c, t, "ai-summary", "AI Summary", iconSparkle, aiTip, !llmReady || busy || current == nil) {
				a.StartAISummary()
			}
		})
		hairline(c, t)

		if msg := a.AIError(current); msg != "" {
			ui.Text(c, msg).FontSize(apple.FontSubheadline).TextColor(t.Danger).
				Padding(apple.Space, apple.SpaceXL)
		} else if current != nil && a.AIQueued(current) {
			ui.Text(c, "Waiting for the local LLM to summarize this article.").
				FontSize(apple.FontSubheadline).TextColor(t.TextMuted).
				Padding(apple.Space, apple.SpaceXL)
		}

		if a.ShowMarkdownRender && !wasPreview && current != nil && a.SummaryDoc != nil {
			current.Summary = a.currentSummaryMarkdown()
		}

		if current == nil {
			empty := ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).
				AlignItems(ui.Center).Gap(apple.Space)
			empty.Children(func() {
				ui.Icon(c, iconSparkle).FontSize(30).TextColor(t.TextMuted)
				ui.Text(c, "No Article Selected").FontSize(apple.FontTitle2).FontWeight(600)
				ui.Text(c, "Choose an article to read its summary.").FontSize(apple.FontBody).
					TextColor(t.TextMuted)
			})
			return
		}

		if !a.ShowMarkdownRender && wasPreview && a.SelectionSource == "summary" {
			a.clearSelectionExplanation()
		}

		if a.mdOpts.Theme == nil {
			a.mdOpts.Theme = &markdown.Theme{}
		}
		a.mdOpts.Theme.Font = a.CurrentFontFamily()
		a.mdOpts.Theme.FontSize = a.CurrentFontSize()
		a.mdOpts.Theme.LinkWeight = 500

		if running {
			scrollPane(c, func() {
				body := ui.Column(c).FillWidth().Padding(apple.Space2X, 26)
				body.Children(func() {
					if strings.TrimSpace(a.AISummaryOutput) == "" {
						ui.Text(c, "Waiting for the local LLM...").
							FontSize(a.CurrentFontSize()).
							TextColor(t.TextMuted)
						return
					}
					markdown.View(c, a.AISummaryOutput, &a.mdOpts)
				})
			})
		} else if a.ShowMarkdownRender {
			scrollPane(c, func() {
				box := ui.Column(c).Selectable().PopoverMenu(func(m *ui.Menu) {
					m.EditItems()
					m.Separator()
					if m.Item("Copy Summary as Markdown").Chosen() {
						writeClipboardText(current.Summary)
					}
				}, ui.PopoverMenuOptions{Panel: kit.GlassPanel(c)})
				box.Children(func() {
					body := ui.Column(c).FillWidth().Padding(apple.Space2X, 26)
					body.Children(func() {
						markdown.View(c, current.Summary, &a.mdOpts)
					})
				})
				a.observeSelection(box, "summary")
			})
		} else {
			if a.SummaryDoc != nil {
				editor := ui.Column(c).Grow(1).FillWidth().Padding(apple.Space2X, 26)
				editor.Children(func() {
					view := richtext.EditorBase(c.Key(fmt.Sprintf("summaryMarkdownEditor_%d", a.ActiveIdx)),
						a.SummaryDoc, richtext.EditorOptions{
							Label:       "Summary",
							Placeholder: "Write the summary in Markdown...",
							Font:        ui.Font{Family: a.CurrentFontFamily(), Size: a.CurrentFontSize()},
						}).Grow(1).FillWidth()
					if view.Changed() {
						latestText := a.currentSummaryMarkdown()
						if latestText != a.LastSummaryText {
							a.LastSummaryText = latestText
							current.Summary = latestText
							a.TriggerDebouncedSave()
						}
					}
				})
			}
		}

		a.renderSelectionExplanation(c, "summary")
	})
}

// aiHeaderButton is a tinted capsule in the summary header that asks the
// local LLM for something.
func aiHeaderButton(c *ui.Context, t *ui.Theme, key, label string, icon *ui.SVG, tip string, disabled bool) bool {
	b := ui.Button(c.Key(key), "").Tooltip(tip).Disabled(disabled).
		Height(apple.ControlHeight).Padding(0, 10).Shrink(0).Gap(6).
		Background(appleInk(t, "BlueTint")).Radius(capsule)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(13).TextColor(t.Accent)
		}
		ui.Text(c, label).FontSize(apple.FontBody).SingleLine().TextColor(t.Accent)
	})
	return b.Clicked()
}

// ---------------------------------------------------------------------
// Dialogs. These are the app's existing modals, redrawn as macOS panels.

func (a *App) renderModals(c *ui.Context) {
	if a.ShowDeleteProjectConfirm {
		a.confirmSheet(c, &a.ShowDeleteProjectConfirm, "Delete Project",
			fmt.Sprintf("Are you sure you want to delete '%s' and all its articles?", a.ActiveProject),
			"Delete", a.DeleteActiveProject)
	}

	if a.ShowDeleteArticleConfirm {
		count := a.ChosenArticles.Len()
		msg := "Are you sure you want to delete the selected article?"
		if count > 1 {
			msg = fmt.Sprintf("Are you sure you want to delete all %d selected articles?", count)
		} else if cur := a.CurrentArticle(); cur != nil {
			msg = fmt.Sprintf("Are you sure you want to delete '%s'?", cur.Title)
		}
		a.confirmSheet(c, &a.ShowDeleteArticleConfirm, "Delete Article", msg,
			"Delete", a.ConfirmDeleteChosenArticles)
	}

	a.newProjectSheet(c)
	a.renameProjectSheet(c)
	a.exportSheet(c)
	a.batchSummarySheet(c)
	a.settingsSheet(c)
}

func (a *App) sheet(c *ui.Context, open *bool, width float32, build func(t *ui.Theme)) {
	t := c.Theme()
	ui.Themed(c, apple.Alert(t)).Children(func() {
		kit.Sheet(c, open, func() {
			ui.Column(c).Width(width).Gap(apple.SpaceL).Children(func() {
				build(t)
			})
		})
	})
}

func (a *App) sheetTitle(c *ui.Context, t *ui.Theme, title, subtitle string) {
	ui.Text(c, title).FontSize(apple.FontTitle2).FontWeight(600).TextColor(t.Text)
	if subtitle != "" {
		ui.Text(c, subtitle).FontSize(apple.FontBody).LineHeight(1.4).
			TextColor(t.TextMuted).Width(0).MinWidthPercent(100)
	}
}

func (a *App) sheetRow(c *ui.Context, t *ui.Theme, label, note string, control func()) {
	row := ui.Row(c).FillWidth().MinHeight(42).Padding(apple.Space, 0).
		Gap(apple.SpaceL).AlignItems(ui.Center)
	row.Children(func() {
		col := ui.Column(c).Gap(1).Grow(1)
		col.Children(func() {
			ui.Text(c, label).FontSize(apple.FontBody).TextColor(t.Text)
			if note != "" {
				ui.Text(c, note).FontSize(apple.FontFootnote).TextColor(t.TextMuted)
			}
		})
		control()
	})
}

func (a *App) sheetFooter(c *ui.Context, t *ui.Theme, cancelLabel string, cancel func(), primaryLabel string, primary func(), danger bool) {
	row := ui.Row(c).FillWidth().Justify(ui.End).Gap(apple.Space)
	row.Children(func() {
		if kit.Button(c, "sheet-cancel", cancelLabel) {
			cancel()
		}
		if danger {
			b := ui.Button(c.Key("sheet-primary"), primaryLabel).
				Height(apple.ControlHeight).Padding(0, 14).Shrink(0).Radius(capsule).AutoFocus()
			b.TextColor(t.Danger)
			if b.Clicked() {
				primary()
			}
		} else if kit.PrimaryButton(c, "sheet-primary", primaryLabel) {
			primary()
		}
	})
}

func (a *App) confirmSheet(c *ui.Context, open *bool, title, message, action string, run func()) {
	a.sheet(c, open, 360, func(t *ui.Theme) {
		a.sheetTitle(c, t, title, message)
		a.sheetFooter(c, t, "Cancel", func() { *open = false }, action, run, true)
	})
}

func (a *App) newProjectSheet(c *ui.Context) {
	if !a.ShowNewProjectModal {
		return
	}
	a.sheet(c, &a.ShowNewProjectModal, 380, func(t *ui.Theme) {
		a.sheetTitle(c, t, "New Project", "")
		ui.Column(c).FillWidth().Gap(apple.Space).Children(func() {
			ui.Text(c, "Project Name").FontSize(apple.FontSubheadline).TextColor(t.TextMuted)
			if ui.TextInput(c.Key("newProjInput"), &a.NewProjectName).
				AutoFocus().Placeholder("Project name...").Submitted() {
				a.CreateProject(a.NewProjectName)
			}
			if a.ProjectNameError != "" {
				ui.Text(c, a.ProjectNameError).FontSize(apple.FontSubheadline).
					TextColor(t.Danger)
			}
		})
		a.sheetFooter(c, t, "Cancel", func() { a.ShowNewProjectModal = false },
			"Create", func() { a.CreateProject(a.NewProjectName) }, false)
	})
}

func (a *App) renameProjectSheet(c *ui.Context) {
	if !a.ShowRenameProjectModal {
		return
	}
	a.sheet(c, &a.ShowRenameProjectModal, 380, func(t *ui.Theme) {
		a.sheetTitle(c, t, "Rename Project", "")
		ui.Column(c).FillWidth().Gap(apple.Space).Children(func() {
			ui.Text(c, "Project Name").FontSize(apple.FontSubheadline).TextColor(t.TextMuted)
			if ui.TextInput(c.Key("renameProjInput"), &a.RenameProjectName).
				AutoFocus().Placeholder("New project name...").Submitted() {
				a.RenameActiveProject(a.RenameProjectName)
			}
			if a.ProjectNameError != "" {
				ui.Text(c, a.ProjectNameError).FontSize(apple.FontSubheadline).
					TextColor(t.Danger)
			}
		})
		a.sheetFooter(c, t, "Cancel", func() { a.ShowRenameProjectModal = false },
			"Rename", func() { a.RenameActiveProject(a.RenameProjectName) }, false)
	})
}

func (a *App) exportSheet(c *ui.Context) {
	if !a.ShowExportModal {
		return
	}
	a.sheet(c, &a.ShowExportModal, 540, func(t *ui.Theme) {
		a.sheetTitle(c, t, "Export Weekly Rollup",
			"Choose a date and a destination. Every article is written to the file, with its summary where one exists.")
		ui.Column(c).FillWidth().Children(func() {
			a.sheetRow(c, t, "Export Date", "", func() {
				ui.DateInput(c.Key("export-date"), &a.SelectedDate).Width(150)
			})
			hairline(c, t)
			a.sheetRow(c, t, "Destination Folder", "", func() {
				ui.TextInput(c.Key("exportDirInput"), &a.ExportDirectory).Width(280)
				if kit.Button(c, "browse-export", "Browse…") {
					a.BrowseExportDirectory()
				}
			})
			hairline(c, t)
			name := fmt.Sprintf("%s %s.md", a.SelectedDate.Format("2006-01-02"), a.ActiveProject)
			a.sheetRow(c, t, "File", "", func() {
				ui.Text(c, name).FontSize(apple.FontBody).TextColor(t.Text)
			})
		})
		if a.ExportError != "" {
			ui.Text(c, a.ExportError).FontSize(apple.FontSubheadline).TextColor(t.Danger)
		}
		a.sheetFooter(c, t, "Cancel", func() { a.ShowExportModal = false }, "Export", func() {
			name := fmt.Sprintf("%s %s.md", a.SelectedDate.Format("2006-01-02"), a.ActiveProject)
			a.PerformExportTo(filepath.Join(a.ExportDirectory, name))
		}, false)
	})
}

func (a *App) batchSummarySheet(c *ui.Context) {
	if !a.ShowBatchSummaryModal {
		return
	}
	if a.BatchMatchingStep == 0 {
		a.sheet(c, &a.ShowBatchSummaryModal, 620, func(t *ui.Theme) {
			a.sheetTitle(c, t, "Match Markdown Summaries",
				"Paste your markdown summaries below. The app matches them to articles by title.")
			emptyCount := 0
			for _, art := range a.Articles {
				if IsSummaryEmpty(art.Summary) {
					emptyCount++
				}
			}
			ui.Column(c).FillWidth().Gap(apple.SpaceL).Children(func() {
				ui.Text(c, fmt.Sprintf("Project has %d articles (%d without summary)", len(a.Articles), emptyCount)).
					FontSize(apple.FontSubheadline).TextColor(t.TextMuted)
				ui.TextArea(c.Key("batchAreaInput"), &a.BatchPastedMarkdown).
					Placeholder("## Article Title\nSummary content here...\n\n## Another Article Title\nSummary content here...").
					Height(240).Grow(1)
				kit.Checkbox(c, &a.BatchIncludeExisting,
					"Include articles that already have summaries")
			})
			if a.BatchMatchError != "" {
				ui.Text(c, a.BatchMatchError).FontSize(apple.FontSubheadline).Bold().
					TextColor(t.Danger)
			}
			a.sheetFooter(c, t, "Cancel", func() { a.ShowBatchSummaryModal = false },
				"Analyze & Match", a.AnalyzeBatchMarkdown, false)
		})
		return
	}

	a.sheet(c, &a.ShowBatchSummaryModal, 620, func(t *ui.Theme) {
		a.sheetTitle(c, t, "Match Markdown Summaries",
			"Verify or adjust the matched articles. Any option set to '[Do Not Match]' will be skipped.")
		ui.Scroll(c).Height(330).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				for i := range a.ParsedSummaryMatches {
					item := &a.ParsedSummaryMatches[i]
					ui.Column(c).FillWidth().Padding(apple.Space, 0).Gap(apple.Space).Children(func() {
						ui.Text(c, "Summary Title: "+item.RawTitle).
							FontSize(apple.FontBody).FontWeight(600).TextColor(t.Text)
						excerpt := item.Body
						if len([]rune(excerpt)) > 120 {
							excerpt = string([]rune(excerpt)[:120]) + "..."
						}
						ui.Text(c, excerpt).FontSize(apple.FontSubheadline).
							TextColor(t.TextMuted).MaxLines(2)
						row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(apple.SpaceL)
						row.Children(func() {
							ui.Text(c, "Assign to:").FontSize(apple.FontSubheadline).
								TextColor(t.TextMuted)
							kit.Select(c, fmt.Sprintf("assignSel_%d", i),
								&item.SelectedOption, a.UnmatchedOptions, 420, "Assign to")
						})
					})
					if i < len(a.ParsedSummaryMatches)-1 {
						hairline(c, t)
					}
				}
			})
		})
		footer := ui.Row(c).FillWidth().Gap(apple.Space).AlignItems(ui.Center)
		footer.Children(func() {
			if kit.Button(c, "back-to-edit", "Back to Edit") {
				a.BatchMatchingStep = 0
			}
			ui.Row(c).Grow(1)
			if kit.Button(c, "cancel-match", "Cancel") {
				a.ShowBatchSummaryModal = false
			}
			if kit.PrimaryButton(c, "apply-matches", "Apply All Matches") {
				a.ApplyBatchMatches()
			}
		})
	})
}

func (a *App) settingsSheet(c *ui.Context) {
	if !a.ShowSettingsModal {
		return
	}
	a.sheet(c, &a.ShowSettingsModal, 540, func(t *ui.Theme) {
		a.sheetTitle(c, t, "Settings", "")
		a.sheetRow(c, t, "Local AI",
			"Local LLM app · "+LocalLLMBaseURL, func() {})
		hairline(c, t)
		ui.Column(c).FillWidth().Padding(apple.Space, 0).Gap(apple.Space).Children(func() {
			row := ui.Row(c).FillWidth().AlignItems(ui.Center)
			row.Children(func() {
				ui.Text(c, "Summary prompt").FontSize(apple.FontBody).TextColor(t.Text)
				ui.Row(c).Grow(1)
				if kit.Button(c, "reset-prompt", "Reset to Default") {
					a.SettingsDraftPrompt = DefaultSummaryPrompt
				}
			})
			ui.TextArea(c.Key("summaryPromptInput"), &a.SettingsDraftPrompt).
				Placeholder(DefaultSummaryPrompt).Height(140).FontSize(apple.FontBody)
		})
		a.sheetFooter(c, t, "Cancel", func() { a.ShowSettingsModal = false }, "Save Settings", func() {
			a.SaveSettingsModal()
			c.Toast("Settings saved")
		}, false)
	})
}

// ---------------------------------------------------------------------
// Window lifecycle helpers.

func (a *App) prepareWindow(win *mygo.Window) {
	win.OnMaximize(func() {
		a.WindowMaximized = true
		win.Invalidate()
	})
	win.OnUnmaximize(func() {
		a.WindowMaximized = false
		win.Invalidate()
	})
	// The debounced save may still be pending when the window closes, so
	// flush it here instead of losing the last edit.
	win.OnClose(func(*mygo.CloseEvent) {
		a.SaveNow()
		if a.LastSaveError != "" {
			log.Printf("mebot: could not save while closing: %s", a.LastSaveError)
		}
		if a.SettingsError != "" {
			log.Printf("mebot: could not save settings while closing: %s", a.SettingsError)
		}
	})
}
