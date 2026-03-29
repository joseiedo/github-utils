package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)


type Repo struct {
	Name        string `json:"name"`
	NameWithOwner string `json:"nameWithOwner"`
	Description string `json:"description"`
	IsPrivate   bool   `json:"isPrivate"`
	IsArchived  bool   `json:"isArchived"`
	UpdatedAt   string `json:"updatedAt"`
	StargazerCount int `json:"stargazerCount"`
}

type App struct {
	app          *tview.Application
	table        *tview.Table
	status       *tview.TextView
	searchInput  *tview.InputField
	pages        *tview.Pages
	repos        []Repo
	visibleRepos []int // indices into repos after filtering
	selected     map[int]bool
	sortDesc     bool // true = newest first
}

func main() {
	a := &App{
		app:          tview.NewApplication(),
		selected:     make(map[int]bool),
		visibleRepos: []int{},
		sortDesc:     true,
	}
	a.run()
}

func (a *App) run() {
	a.buildUI()
	a.runPreflight()

	if err := a.app.Run(); err != nil {
		panic(err)
	}
}

func (a *App) runPreflight() {
	checks := []string{
		"gh CLI installed",
		"authenticated with GitHub",
		"delete permission (delete_repo scope)",
	}

	tbl := tview.NewTable().SetBorders(false)
	tbl.SetBackgroundColor(tcell.ColorDefault)

	// Pre-populate all rows as "pending"
	for i, label := range checks {
		tbl.SetCell(i, 0, tview.NewTableCell("  [gray]⋯[white]").SetBackgroundColor(tcell.ColorDefault))
		tbl.SetCell(i, 1, tview.NewTableCell(" "+label).SetBackgroundColor(tcell.ColorDefault))
		tbl.SetCell(i, 2, tview.NewTableCell("").SetBackgroundColor(tcell.ColorDefault).SetExpansion(1))
	}

	noteRow := len(checks) + 1
	note := tview.NewTextView().SetDynamicColors(true)
	note.SetBackgroundColor(tcell.ColorDefault)

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tbl, len(checks)+2, 0, false).
		AddItem(note, 0, 1, false)
	layout.SetBorder(true).SetTitle(" Checking environment ").SetTitleColor(tcell.ColorYellow)
	_ = noteRow

	a.pages.AddPage("preflight", layout, true, true)

	setRow := func(i int, ok bool, extra string) {
		a.app.QueueUpdateDraw(func() {
			icon := "[green]✓[white]"
			if !ok {
				icon = "[red]✗[white]"
			}
			tbl.SetCell(i, 0, tview.NewTableCell("  "+icon).SetBackgroundColor(tcell.ColorDefault))
			if extra != "" {
				color := "gray"
				if !ok {
					color = "red"
				}
				tbl.SetCell(i, 2, tview.NewTableCell(fmt.Sprintf(" [%s]%s[white]", color, extra)).
					SetBackgroundColor(tcell.ColorDefault).SetExpansion(1))
			}
		})
	}

	setNote := func(msg string) {
		a.app.QueueUpdateDraw(func() { note.SetText("\n " + msg) })
	}

	go func() {
		// 1. gh installed
		ghPath, err := exec.LookPath("gh")
		if err != nil {
			setRow(0, false, "not found in PATH")
			setNote("[red]Install gh CLI: https://cli.github.com[white]")
			return
		}
		setRow(0, true, ghPath)

		// 2. authenticated
		authOut, err := exec.Command("gh", "auth", "status").CombinedOutput()
		authStr := string(authOut)
		if err != nil {
			setRow(1, false, "not logged in")
			setNote("[red]Run: gh auth login[white]")
			return
		}
		setRow(1, true, "")

		// 3. delete_repo scope
		hasDelete := strings.Contains(authStr, "delete_repo")
		if !hasDelete {
			setRow(2, false, "scope missing")
			setNote("[red]Run: gh auth refresh -s delete_repo[white]")
			return
		}
		setRow(2, true, "")

		// All good — transition
		setNote("[green]All checks passed.[white] Loading repositories...")
		a.app.QueueUpdateDraw(func() {
			a.pages.RemovePage("preflight")
		})
		a.loadRepos()
	}()
}

func (a *App) buildUI() {
	a.table = tview.NewTable().SetBorders(false).SetSelectable(true, false)
	a.table.SetBackgroundColor(tcell.ColorDefault)
	a.table.SetSelectedStyle(tcell.StyleDefault.Foreground(tcell.ColorGreen))

	a.status = tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignLeft)
	a.status.SetBackgroundColor(tcell.ColorDefault)

	a.searchInput = tview.NewInputField().
		SetLabel(" / ").
		SetLabelColor(tcell.ColorYellow).
		SetFieldBackgroundColor(tcell.ColorDefault).
		SetFieldTextColor(tcell.ColorWhite)
	a.searchInput.SetBackgroundColor(tcell.ColorDefault)
	a.searchInput.SetChangedFunc(func(text string) {
		a.applyFilter(text)
	})
	a.searchInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			a.searchInput.SetText("")
			a.applyFilter("")
		}
		a.app.SetFocus(a.table)
	})

	help := tview.NewTextView().
		SetDynamicColors(true).
		SetText("[yellow]SPACE/ENTER[white] select  [yellow]O[white] open  [yellow]A[white] archive  [yellow]V[white] visibility  [yellow]D[white] delete  [yellow]^A[white] all  [yellow]S[white] sort  [yellow]/[white] search  [yellow]Q[white] quit")
	help.SetBackgroundColor(tcell.ColorDefault)

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.table, 0, 1, true).
		AddItem(a.searchInput, 1, 0, false).
		AddItem(a.status, 1, 0, false).
		AddItem(help, 1, 0, false)

	a.pages = tview.NewPages().AddPage("main", layout, true, true)

	a.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		row, _ := a.table.GetSelection()
		dataRow := row - 1 // subtract header

		toggleSelect := func() {
			if dataRow >= 0 && dataRow < len(a.visibleRepos) {
				repoIdx := a.visibleRepos[dataRow]
				a.selected[repoIdx] = !a.selected[repoIdx]
				a.renderRow(row, dataRow)
				a.updateStatus()
			}
		}

		switch {
		case event.Key() == tcell.KeyRune && event.Rune() == ' ':
			toggleSelect()
			return nil

		case event.Key() == tcell.KeyEnter:
			toggleSelect()
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 'o' || event.Rune() == 'O'):
			if dataRow >= 0 && dataRow < len(a.visibleRepos) {
				name := a.repos[a.visibleRepos[dataRow]].NameWithOwner
				go exec.Command("gh", "repo", "view", "--web", name).Run()
			}
			return nil

		case event.Key() == tcell.KeyCtrlA:
			allSelected := len(a.selected) == len(a.visibleRepos)
			for _, repoIdx := range a.visibleRepos {
				if allSelected {
					delete(a.selected, repoIdx)
				} else {
					a.selected[repoIdx] = true
				}
			}
			a.renderTable()
			a.updateStatus()
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 'a' || event.Rune() == 'A'):
			if len(a.selected) > 0 {
				a.confirmArchive()
			}
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 'v' || event.Rune() == 'V'):
			if len(a.selected) > 0 {
				a.confirmVisibility()
			}
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 'd' || event.Rune() == 'D'):
			if len(a.selected) > 0 {
				a.confirmDelete()
			}
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 'q' || event.Rune() == 'Q'):
			a.app.Stop()
			return nil

		case event.Key() == tcell.KeyRune && event.Rune() == '/':
			a.app.SetFocus(a.searchInput)
			return nil

		case event.Key() == tcell.KeyRune && (event.Rune() == 's' || event.Rune() == 'S'):
			a.sortDesc = !a.sortDesc
			a.sortRepos()
			a.applyFilter(a.searchInput.GetText())
			return nil
		}
		return event
	})

	a.app.SetRoot(a.pages, true)
}

func (a *App) loadRepos() {
	a.setStatus("[yellow]Loading repositories...[white]")

	go func() {
		repos, err := fetchRepos()
		a.app.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("[red]Error: %s[white]", err.Error()))
				return
			}
			a.repos = repos
			a.sortRepos()
			a.applyFilter(a.searchInput.GetText())
			a.updateStatus()
		})
	}()
}

func fetchRepos() ([]Repo, error) {
	cmd := exec.Command("gh", "repo", "list",
		"--limit", "200",
		"--json", "name,nameWithOwner,description,isPrivate,isArchived,updatedAt,stargazerCount",
	)
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, err
	}

	var repos []Repo
	if err := json.Unmarshal(out, &repos); err != nil {
		return nil, err
	}

	return repos, nil
}

func (a *App) sortRepos() {
	sort.SliceStable(a.repos, func(i, j int) bool {
		if a.sortDesc {
			return a.repos[i].UpdatedAt > a.repos[j].UpdatedAt
		}
		return a.repos[i].UpdatedAt < a.repos[j].UpdatedAt
	})
}

func (a *App) applyFilter(query string) {
	query = strings.ToLower(query)
	a.visibleRepos = a.visibleRepos[:0]
	for i, r := range a.repos {
		if query == "" || strings.Contains(strings.ToLower(r.NameWithOwner), query) {
			a.visibleRepos = append(a.visibleRepos, i)
		}
	}
	a.renderTable()
}

func (a *App) renderTable() {
	a.table.Clear()

	sortIndicator := "↓"
	if !a.sortDesc {
		sortIndicator = "↑"
	}
	headers := []string{"", "Repository", "Visibility", "Stars", "Updated " + sortIndicator}
	for col, h := range headers {
		cell := tview.NewTableCell(h).
			SetTextColor(tcell.ColorYellow).
			SetSelectable(false).
			SetExpansion(map[int]int{1: 3, 4: 2}[col])
		a.table.SetCell(0, col, cell)
	}

	for i := range a.visibleRepos {
		a.renderRow(i+1, i)
	}
}

// renderRow renders table row tableRow (1-based) for visibleRepos index dataRow.
func (a *App) renderRow(tableRow, dataRow int) {
	repoIdx := a.visibleRepos[dataRow]
	repo := a.repos[repoIdx]

	checkbox := "[ ]"
	checkColor := tcell.ColorDefault
	nameColor := tcell.ColorWhite
	if a.selected[repoIdx] {
		checkbox = "[✗]"
		checkColor = tcell.ColorGreen
		nameColor = tcell.ColorGreen
	}

	visibility := "public"
	visColor := tcell.ColorLightGreen
	if repo.IsPrivate {
		visibility = "private"
		visColor = tcell.ColorGray
	}
	if repo.IsArchived {
		visibility += " archived"
		visColor = tcell.ColorYellow
	}

	updated := repo.UpdatedAt
	if len(updated) >= 10 {
		updated = updated[:10]
	}

	cells := []struct {
		text  string
		color tcell.Color
		exp   int
	}{
		{checkbox, checkColor, 0},
		{repo.NameWithOwner, nameColor, 3},
		{visibility, visColor, 0},
		{fmt.Sprintf("%d", repo.StargazerCount), tcell.ColorDefault, 0},
		{updated, tcell.ColorDefault, 2},
	}

	for col, c := range cells {
		cell := tview.NewTableCell(c.text).SetTextColor(c.color)
		if c.exp > 0 {
			cell.SetExpansion(c.exp)
		}
		a.table.SetCell(tableRow, col, cell)
	}
}

func (a *App) updateStatus() {
	count := len(a.selected)
	total := len(a.repos)
	if count == 0 {
		a.setStatus(fmt.Sprintf("[white]%d repositories[white]", total))
	} else {
		a.setStatus(fmt.Sprintf("[green]%d selected[white] of %d repositories", count, total))
	}
}

func (a *App) setStatus(msg string) {
	a.status.SetText(" " + msg)
}

func (a *App) selectedNames() []string {
	names := make([]string, 0, len(a.selected))
	for i := range a.selected {
		names = append(names, a.repos[i].NameWithOwner)
	}
	sort.Strings(names)
	return names
}

func previewList(names []string) string {
	if len(names) <= 10 {
		return strings.Join(names, "\n  ")
	}
	return strings.Join(names[:10], "\n  ") + fmt.Sprintf("\n  ... and %d more", len(names)-10)
}

func (a *App) confirmDelete() {
	names := a.selectedNames()
	msg := fmt.Sprintf("Delete [red]%d[white] repositories?\n\n  [yellow]%s[white]\n\nThis [red]cannot[white] be undone.", len(names), previewList(names))

	modal := tview.NewModal().
		SetText(msg).
		AddButtons([]string{"Cancel", "Delete"}).
		SetDoneFunc(func(_ int, label string) {
			a.pages.RemovePage("confirm")
			if label == "Delete" {
				a.runBatchOp("Deleting repositories", "deleted",
					func(name string) []string { return []string{"repo", "delete", "--yes", name} },
					names)
			}
		})

	a.pages.AddPage("confirm", modal, true, true)
}

func (a *App) confirmVisibility() {
	names := a.selectedNames()
	msg := fmt.Sprintf(
		"Change visibility of [yellow]%d[white] repositories?\n\n  [yellow]%s[white]\n\n[yellow]→ Public:[white] code, history, issues become visible to everyone and can be forked.\n[yellow]→ Private:[white] forks may be detached, GitHub Pages unpublished, stars/watchers removed.",
		len(names), previewList(names),
	)

	modal := tview.NewModal().
		SetText(msg).
		AddButtons([]string{"Cancel", "Make Private", "Make Public"}).
		SetDoneFunc(func(_ int, label string) {
			a.pages.RemovePage("confirm")
			switch label {
			case "Make Public":
				a.runBatchOp("Making repositories public", "made public",
					func(name string) []string {
					return []string{"repo", "edit", name, "--visibility", "public", "--accept-visibility-change-consequences"}
				},
					names)
			case "Make Private":
				a.runBatchOp("Making repositories private", "made private",
					func(name string) []string {
						return []string{"repo", "edit", name, "--visibility", "private", "--accept-visibility-change-consequences"}
					},
					names)
			}
		})

	a.pages.AddPage("confirm", modal, true, true)
}

func (a *App) confirmArchive() {
	names := a.selectedNames()
	msg := fmt.Sprintf("Archive [yellow]%d[white] repositories?\n\n  [yellow]%s[white]\n\nRepositories will become read-only.", len(names), previewList(names))

	modal := tview.NewModal().
		SetText(msg).
		AddButtons([]string{"Cancel", "Archive"}).
		SetDoneFunc(func(_ int, label string) {
			a.pages.RemovePage("confirm")
			if label == "Archive" {
				a.runBatchOp("Archiving repositories", "archived",
					func(name string) []string { return []string{"repo", "archive", "--yes", name} },
					names)
			}
		})

	a.pages.AddPage("confirm", modal, true, true)
}

// runBatchOp opens a progress panel and runs ghArgs(name) for each name.
// verb is shown in the log (e.g. "deleted", "archived"), title is the panel header.
func (a *App) runBatchOp(title, verb string, ghArgs func(string) []string, names []string) {
	total := len(names)

	logView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWordWrap(true)
	logView.SetBackgroundColor(tcell.ColorDefault)
	logView.SetBorder(true).SetTitle(" " + title + " ").SetTitleColor(tcell.ColorYellow)

	doneBtn := tview.NewButton("Close").
		SetSelectedFunc(func() {
			a.pages.RemovePage("progress")
			a.selected = make(map[int]bool)
			a.reloadRepos()
		})
	doneBtn.SetBackgroundColor(tcell.ColorDefault)
	doneBtn.SetStyle(tcell.StyleDefault.Foreground(tcell.ColorWhite))
	doneBtn.SetActivatedStyle(tcell.StyleDefault.Foreground(tcell.ColorGreen))
	doneBtn.SetDisabled(true)

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(logView, 0, 1, false).
		AddItem(doneBtn, 1, 0, true)

	a.pages.AddPage("progress", layout, true, true)
	a.app.SetFocus(logView)

	appendLog := func(line string) {
		a.app.QueueUpdateDraw(func() {
			fmt.Fprintln(logView, line)
			logView.ScrollToEnd()
		})
	}

	go func() {
		succeeded := 0
		failed := 0

		for i, name := range names {
			appendLog(fmt.Sprintf("[yellow](%d/%d)[white] %s [cyan]%s[white]...", i+1, total, title, name))

			cmd := exec.Command("gh", ghArgs(name)...)
			out, err := cmd.CombinedOutput()
			output := strings.TrimSpace(string(out))

			if err != nil {
				failed++
				appendLog("  [red]✗ failed[white]")
				if output != "" {
					appendLog(fmt.Sprintf("  [red]%s[white]", output))
				}
			} else {
				succeeded++
				msg := fmt.Sprintf("  [green]✓ %s[white]", verb)
				if output != "" {
					msg += " — " + output
				}
				appendLog(msg)
			}
		}

		appendLog("")
		if failed == 0 {
			appendLog(fmt.Sprintf("[green]Done. %d/%d %s.[white]", succeeded, total, verb))
		} else {
			appendLog(fmt.Sprintf("[yellow]Done. %d %s, [red]%d failed[white].", succeeded, verb, failed))
		}

		a.app.QueueUpdateDraw(func() {
			doneBtn.SetDisabled(false)
			a.app.SetFocus(doneBtn)
		})
	}()
}

func (a *App) reloadRepos() {
	a.setStatus("[yellow]Refreshing...[white]")
	go func() {
		repos, err := fetchRepos()
		a.app.QueueUpdateDraw(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("[red]Error reloading: %s[white]", err.Error()))
				return
			}
			a.repos = repos
			a.sortRepos()
			a.applyFilter(a.searchInput.GetText())
			a.updateStatus()
		})
	}()
}
